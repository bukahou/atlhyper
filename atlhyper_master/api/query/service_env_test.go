package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// envSnap 同一个命名空间、同名的服务在 dev 与 prod 两个环境里各有数据；另一个命名空间里有同名的服务（没报环境）
func envSnap() *cluster.ClusterSnapshot {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop", Environment: "dev", RPS: 1, SpanCount: 10, SuccessRate: 1, P95Ms: 10},
			{Name: "checkout", Namespace: "shop", Environment: "prod", RPS: 100, SpanCount: 1000, SuccessRate: 0.9, P95Ms: 300},
			{Name: "checkout", Namespace: "shop-b", RPS: 5, SpanCount: 50, SuccessRate: 1, P95Ms: 20},
		},
		APMOperations: []apm.OperationStats{
			{ServiceName: "checkout", Namespace: "shop", Environment: "dev", OperationName: "GET /cart", P95Ms: 10, SuccessRate: 1},
			{ServiceName: "checkout", Namespace: "shop", Environment: "prod", OperationName: "GET /cart", P95Ms: 300, SuccessRate: 0.9},
			{ServiceName: "checkout", Namespace: "shop-b", OperationName: "POST /pay", P95Ms: 20, SuccessRate: 1},
		},
		APMTimeSeries: []cluster.APMServiceTimeSeries{
			{ServiceName: "checkout", Namespace: "shop", Environment: "dev", Points: []cluster.APMTimePoint{{Timestamp: t0, RPS: 1}}},
			{ServiceName: "checkout", Namespace: "shop", Environment: "prod", Points: []cluster.APMTimePoint{{Timestamp: t0, RPS: 100}}},
			{ServiceName: "checkout", Namespace: "shop-b", Points: []cluster.APMTimePoint{{Timestamp: t0, RPS: 5}}},
		},
	}}
}

func strp(s string) *string { return &s }

// 列表：一行 =（命名空间，服务名，环境），曲线按环境对行；环境的个数数全部行，命名空间的个数只数所选环境
func TestServiceList_PerEnvironment(t *testing.T) {
	v := serviceListView(envSnap(), nil, nil, recentReleases{}, apm.ServiceScope{})
	if len(v.Items) != 3 {
		t.Fatalf("三行：%+v", v.Items)
	}
	byKey := map[apm.ServiceRef]model.ServiceRow{}
	for _, r := range v.Items {
		byKey[apm.ServiceRef{Namespace: r.Namespace, Name: r.Name, Environment: r.Environment}] = r
	}
	dev, prod := byKey[apm.ServiceRef{Namespace: "shop", Name: "checkout", Environment: "dev"}], byKey[apm.ServiceRef{Namespace: "shop", Name: "checkout", Environment: "prod"}]
	if dev.RPS != 1 || prod.RPS != 100 || len(dev.Series.RPS) != 1 || dev.Series.RPS[0] != 1 || prod.Series.RPS[0] != 100 {
		t.Errorf("各环境各算各的（数与曲线）：dev %+v prod %+v", dev, prod)
	}
	want := []model.EnvironmentFacet{{Name: "dev", Count: 1}, {Name: "prod", Count: 1}, {Name: "", Count: 1}}
	if len(v.Facets.Environments) != 3 || v.Facets.Environments[0] != want[0] || v.Facets.Environments[1] != want[1] || v.Facets.Environments[2] != want[2] {
		t.Errorf("环境的个数（未标环境排最后）：%+v", v.Facets.Environments)
	}

	only := serviceListView(envSnap(), nil, nil, recentReleases{}, apm.ServiceScope{Env: strp("prod")})
	if len(only.Items) != 1 || only.Items[0].Environment != "prod" {
		t.Errorf("只列 prod：%+v", only.Items)
	}
	if len(only.Facets.Environments) != 3 || len(only.Facets.Namespaces) != 1 || only.Facets.Namespaces[0].Count != 1 {
		t.Errorf("环境的个数照样数全部，命名空间只数所选环境：%+v", only.Facets)
	}
	unlabeled := serviceListView(envSnap(), nil, nil, recentReleases{}, apm.ServiceScope{Env: strp("")})
	if len(unlabeled.Items) != 1 || unlabeled.Items[0].Namespace != "shop-b" {
		t.Errorf("只列未标环境：%+v", unlabeled.Items)
	}
}

// 阳性对照：没报环境的服务（现在的样子）—— 行、曲线与改之前一样，环境为空串
func TestServiceList_UnlabeledLikeBefore(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "gateway", Namespace: "shop", RPS: 3, SpanCount: 9, SuccessRate: 1}},
		APMTimeSeries: []cluster.APMServiceTimeSeries{{ServiceName: "gateway", Namespace: "shop", Points: []cluster.APMTimePoint{{RPS: 3}}}},
	}}
	v := serviceListView(snap, nil, nil, recentReleases{}, apm.ServiceScope{})
	if len(v.Items) != 1 || v.Items[0].Environment != "" || v.Items[0].RPS != 3 || len(v.Items[0].Series.RPS) != 1 {
		t.Errorf("%+v", v.Items)
	}
	if len(v.Facets.Environments) != 1 || v.Facets.Environments[0] != (model.EnvironmentFacet{Name: "", Count: 1}) {
		t.Errorf("%+v", v.Facets.Environments)
	}
}

// 详情：几个环境而没指定时先选（链路那几部分不合在一起算）；指定了看那一个；两个命名空间里同名的服务，接口统计不再合在一起
func TestServiceDetail_Environments(t *testing.T) {
	d := serviceDetail(envSnap(), "c1", "shop", "checkout", nil, nil)
	if d == nil || !d.EnvironmentRequired || d.Service.Traced || len(d.Operations) != 0 || len(d.Series.RPS) != 0 {
		t.Fatalf("没指定环境、有两个：先选，统计为空：%+v", d)
	}
	if len(d.Environments) != 2 || d.Environments[0] != (model.ServiceEnvironment{Name: "dev"}) || d.Environments[1] != (model.ServiceEnvironment{Name: "prod"}) {
		t.Errorf("环境清单：%+v", d.Environments)
	}

	prod := serviceDetail(envSnap(), "c1", "shop", "checkout", nil, strp("prod"))
	if prod.EnvironmentRequired || prod.Service.Environment != "prod" || prod.Service.RPS != 100 || len(prod.Series.RPS) != 1 || prod.Series.RPS[0] != 100 {
		t.Errorf("看 prod：%+v", prod.Service)
	}
	if len(prod.Operations) != 1 || prod.Operations[0].P95Ms != 300 {
		t.Errorf("prod 的接口：%+v", prod.Operations)
	}
	if len(prod.Environments) != 2 || !prod.Environments[1].Current || prod.Environments[0].Current {
		t.Errorf("当前环境：%+v", prod.Environments)
	}

	other := serviceDetail(envSnap(), "c1", "shop-b", "checkout", nil, nil)
	if other.EnvironmentRequired || other.Service.Environment != "" || other.Service.RPS != 5 {
		t.Errorf("只有一个环境（未标）：直接看它：%+v", other.Service)
	}
	if len(other.Operations) != 1 || other.Operations[0].Name != "POST /pay" {
		t.Errorf("另一个命名空间里同名的服务：接口不混进来：%+v", other.Operations)
	}

	gone := serviceDetail(envSnap(), "c1", "shop", "checkout", nil, strp("staging"))
	if gone == nil || gone.Service.Traced || len(gone.Environments) != 3 || gone.Environments[2] != (model.ServiceEnvironment{Name: "staging", Current: true}) {
		t.Errorf("指定的环境这段时间没有数据：照样打开、列上它：%+v", gone)
	}
}

// 旧版 Agent：接口统计不带命名空间与环境，按服务名认（与以前一样）
func TestServiceDetail_LegacyAgentOperations(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 1, SpanCount: 1, SuccessRate: 1}},
		APMOperations: []apm.OperationStats{{ServiceName: "checkout", OperationName: "GET /a", SuccessRate: 1}, {ServiceName: "gateway", OperationName: "GET /b"}},
	}}
	d := serviceDetail(snap, "c1", "shop", "checkout", nil, nil)
	if len(d.Operations) != 1 || d.Operations[0].Name != "GET /a" || len(d.Environments) != 1 || !d.Environments[0].Current {
		t.Errorf("%+v %+v", d.Operations, d.Environments)
	}
}

// 按时间窗只查这个服务的曲线（带桶长）：没给环境时这个服务只有一个环境，照样对上
func TestDetailSeriesOf_WindowSingleService(t *testing.T) {
	win := []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", StepSeconds: 60, Points: []cluster.APMTimePoint{{RPS: 2}}}}
	if ts := detailSeriesOf(win, "shop", "checkout", "dev"); ts == nil {
		t.Error("按时间窗查到的这个服务的曲线")
	}
	snapOnly := []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Environment: "prod", Points: []cluster.APMTimePoint{{RPS: 2}}}}
	if ts := detailSeriesOf(snapOnly, "shop", "checkout", "dev"); ts != nil {
		t.Error("快照里别的环境的曲线不拿来用")
	}
}

// 按组看：正式里有写了 prod 的，也有没写环境的（不能因为没写就不见）；没有链路数据的按命名空间的结尾分
func TestServiceList_EnvGroup(t *testing.T) {
	snap := envSnap()
	for _, ns := range []string{"blog", "blog-dev"} {
		svc := cluster.Service{Selector: map[string]string{"app": "blog"}}
		svc.Summary.Namespace, svc.Summary.Name = ns, "blog-web"
		snap.Services = append(snap.Services, svc)
	}
	names := func(group string) string {
		v, out := serviceListView(snap, nil, nil, recentReleases{}, apm.ServiceScope{EnvGroup: group}), ""
		for _, r := range v.Items {
			out += r.Namespace + "/" + r.Name + "@" + r.Environment + " "
		}
		for _, r := range v.Untraced {
			out += "+" + r.Namespace + " "
		}
		return out
	}
	if got := names("production"); !strings.Contains(got, "@prod ") || !strings.Contains(got, "@ ") || strings.Contains(got, "@dev") || !strings.Contains(got, "+blog ") || strings.Contains(got, "+blog-dev") {
		t.Errorf("正式：%s", got)
	}
	if got := names("dev"); !strings.Contains(got, "@dev ") || strings.Contains(got, "@prod") || !strings.HasSuffix(got, "+blog-dev ") {
		t.Errorf("开发：%s", got)
	}
}
