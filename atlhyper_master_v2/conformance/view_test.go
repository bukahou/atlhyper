package conformance

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var checkedAt = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func fullReport(services ...apm.ServiceConformance) *apm.ConformanceReport {
	return &apm.ConformanceReport{CheckedAt: checkedAt, WindowMinutes: 15, Digest: apm.ConformanceDigest(services), Full: true, Services: services}
}

func strp(s string) *string { return &s }

func withUnrecognized() apm.ServiceConformance {
	s := baseService()
	s.ResourceKeys = append(s.ResourceKeys, "cluster.name")
	setKind(&s, apm.SpanKindServer, []string{"http.request.method", "http.response.status_code", "http.route", "http.host"})
	return s
}

// 0 级拿不到「收到了但不认识的名字」：hidden，名字为空，数照给；有权限时给全
func TestServiceView_UnrecognizedNeedsPermission(t *testing.T) {
	otel := &cluster.OTelSnapshot{Conformance: fullReport(withUnrecognized())}
	guest := ServiceView(otel, "shop", "checkout", strp("prod"), false, nil)
	if guest.Status != model.ConformanceStatusOK {
		t.Fatalf("状态 = %s", guest.Status)
	}
	if !guest.Unrecognized.Hidden || len(guest.Unrecognized.Names) != 0 || guest.Unrecognized.Count != 2 {
		t.Errorf("0 级：%+v", guest.Unrecognized)
	}
	viewer := ServiceView(otel, "shop", "checkout", strp("prod"), true, nil)
	if viewer.Unrecognized.Hidden || len(viewer.Unrecognized.Names) != 2 || viewer.Unrecognized.Names[0].Name != "cluster.name" {
		t.Errorf("1 级：%+v", viewer.Unrecognized)
	}
	if guest.CheckedAt != "2026-12-01T03:00:00Z" || guest.Window.Minutes != 15 || guest.Convention != "otel-semconv" || len(guest.Items) != 15 {
		t.Errorf("头：%+v", guest)
	}
}

// 旧版 Agent（快照不带体检）不显示成全部缺；没有 OTel、还没到、时间窗里没见到各有自己的状态
func TestServiceView_States(t *testing.T) {
	cases := []struct {
		name   string
		otel   *cluster.OTelSnapshot
		env    *string
		status string
	}{
		{"没有 OTel", nil, nil, model.ConformanceStatusNoOTel},
		{"旧版 Agent", &cluster.OTelSnapshot{MetricsNodes: make([]metrics.NodeMetrics, 3)}, nil, model.ConformanceStatusUnsupported},
		{"支持但还没查完", &cluster.OTelSnapshot{Conformance: &apm.ConformanceReport{WindowMinutes: 15}}, nil, model.ConformanceStatusPending},
		{"只有摘要、主控手里没有完整结果", &cluster.OTelSnapshot{Conformance: &apm.ConformanceReport{CheckedAt: checkedAt, Digest: "abc", WindowMinutes: 15}}, nil, model.ConformanceStatusPending},
		{"时间窗里没见到", &cluster.OTelSnapshot{Conformance: fullReport()}, nil, model.ConformanceStatusNotSeen},
		{"环境对不上", &cluster.OTelSnapshot{Conformance: fullReport(baseService())}, strp("dev"), model.ConformanceStatusNotSeen},
		{"只有一个环境、不带 env", &cluster.OTelSnapshot{Conformance: fullReport(baseService())}, nil, model.ConformanceStatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := ServiceView(c.otel, "shop", "checkout", c.env, true, nil)
			if v.Status != c.status {
				t.Fatalf("状态 = %s，want %s", v.Status, c.status)
			}
			if c.status != model.ConformanceStatusOK && (len(v.Items) != 0 || v.Summary != (model.ConformanceSummary{}) || v.Items == nil) {
				t.Errorf("没有结果时不列检查项（不显示成全部缺）：%+v", v)
			}
		})
	}
}

// 有几个环境、不带 env：先选环境，后端给出几个环境
func TestServiceView_EnvironmentRequired(t *testing.T) {
	prod, dev := baseService(), baseService()
	dev.Environment = "dev"
	v := ServiceView(&cluster.OTelSnapshot{Conformance: fullReport(dev, prod)}, "shop", "checkout", nil, true, nil)
	if v.Status != model.ConformanceStatusEnvironmentRequired || len(v.Environments) != 2 || v.Environments[0] != "dev" {
		t.Errorf("%+v", v)
	}
	if v := ServiceView(&cluster.OTelSnapshot{Conformance: fullReport(dev, prod)}, "shop", "checkout", strp("dev"), true, nil); v.Status != model.ConformanceStatusOK || v.Service.Environment != "dev" {
		t.Errorf("带 env：%+v", v)
	}
}

// 一览：缺项多的在前；每行的汇总与单个服务的明细一致；各检查项缺的服务数由后端数
func TestListView_SortedAndConsistent(t *testing.T) {
	full := baseService()
	noEnv := baseService()
	noEnv.Name = "gateway"
	noEnv.ResourceKeys = withKeys(noEnv.ResourceKeys, []string{"deployment.environment.name", "service.version"})
	noEnv.VersionSpans = 0
	legacyEnv := baseService()
	legacyEnv.Name = "cart"
	legacyEnv.ResourceKeys = withKeys(legacyEnv.ResourceKeys, []string{"deployment.environment.name"}, "deployment.environment")
	otel := &cluster.OTelSnapshot{Conformance: fullReport(full, noEnv, legacyEnv)}

	list := ListView(otel, nil, nil)
	if list.Status != model.ConformanceStatusOK || len(list.Rows) != 2 || len(list.Complete) != 1 {
		t.Fatalf("%+v", list)
	}
	if list.Rows[0].Name != "gateway" || list.Rows[1].Name != "cart" || list.Complete[0].Name != "checkout" {
		t.Errorf("顺序 = %s, %s；报齐的 %s", list.Rows[0].Name, list.Rows[1].Name, list.Complete[0].Name)
	}
	for _, row := range slices.Concat(list.Rows, list.Complete) {
		d := ServiceView(otel, row.Namespace, row.Name, &row.Environment, false, nil)
		if d.Summary != row.Summary {
			t.Errorf("%s：一览 %+v，明细 %+v", row.Name, row.Summary, d.Summary)
		}
	}
	if len(list.Rows[0].Missing) != 2 || list.Rows[0].Missing[0] != "deployment.environment.name" {
		t.Errorf("缺的项：%v", list.Rows[0].Missing)
	}
	counts := map[string]model.ConformanceKeyCount{}
	for _, k := range list.Keys {
		counts[k.Key] = k
	}
	if c := counts["deployment.environment.name"]; c.Missing != 1 || c.Legacy != 1 {
		t.Errorf("环境：%+v", c)
	}
	if c := counts["service.version"]; c.Missing != 1 || c.Legacy != 0 {
		t.Errorf("版本：%+v", c)
	}
	if _, ok := counts["service.name"]; ok {
		t.Error("没有缺也没有旧名的项不列")
	}
	if only := ListView(otel, strp("dev"), nil); len(only.Rows) != 0 || only.Status != model.ConformanceStatusOK {
		t.Errorf("按环境筛：%+v", only)
	}
	if old := ListView(&cluster.OTelSnapshot{}, nil, nil); old.Status != model.ConformanceStatusUnsupported || old.Rows == nil || old.Complete == nil || len(old.Rows) != 0 {
		t.Errorf("旧版 Agent：%+v", old)
	}
}
