package alertcond

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/model/cluster"
)

type fakeProbes struct {
	statuses []model.ProbeHostStatus
	series   *model.ProbeSeries
	asked    int
}

func (f *fakeProbes) ProbeStatuses(context.Context, string) ([]model.ProbeHostStatus, error) {
	f.asked++
	return f.statuses, nil
}

func (f *fakeProbes) ProbeSeriesSince(context.Context, string, string, time.Duration, time.Duration) (*model.ProbeSeries, error) {
	return f.series, nil
}

const shopHost = "shop.example.com"

func probeInput(metric, op string, threshold float64) model.ConditionInput {
	return model.ConditionInput{ClusterID: "c1", Name: "下单页打不开", Source: model.ConditionSourceProbe,
		Target: model.ConditionTarget{Kind: model.ConditionTargetHost, Name: shopHost}, Metric: metric, Op: op,
		Threshold: ptr(threshold), ForSeconds: ptr(0), Severity: severity.High, Enabled: ptr(true)}
}

func routedSnap() *cluster.ClusterSnapshot {
	snap := snapWith(1)
	snap.Routes = []cluster.HostRoute{{Host: shopHost, Backends: []string{"shop/web", "shop/zz"}}}
	return snap
}

// 探测的读数：只看这个域名、有探测结果的；落在域名背后第一个服务的入口上（故障链从入口画起）；没有路由的落在域名自身
func TestProbeReadings(t *testing.T) {
	statuses := []model.ProbeHostStatus{
		{Host: shopHost, Known: true, ConsecutiveFailures: 4, CertKnown: true, CertDaysLeft: 9},
		{Host: "other.example.com", Known: true, ConsecutiveFailures: 9},
		{Host: "lost.example.com", Known: false},
	}
	snap := routedSnap()
	rs := probeReadings(statuses, snap, model.ConditionTarget{Kind: model.ConditionTargetHost, Name: shopHost}, "probe.consecutive_failures")
	if len(rs) != 1 || rs[0].value != 4 || rs[0].entityKey != aiops.IngressEntityKey("shop/web") || rs[0].kind != "ingress" {
		t.Errorf("连续失败：%+v", rs)
	}
	if rs := probeReadings(statuses, snap, model.ConditionTarget{Kind: model.ConditionTargetHost, Name: shopHost}, "probe.cert_days_left"); len(rs) != 1 || rs[0].value != 9 {
		t.Errorf("证书剩余天数：%+v", rs)
	}
	if rs := probeReadings(statuses, snap, model.ConditionTarget{Kind: model.ConditionTargetHost, Name: "other.example.com"}, "probe.cert_days_left"); len(rs) != 0 {
		t.Errorf("证书没读到时没有读数：%+v", rs)
	}
	if rs := probeReadings(statuses, snap, model.ConditionTarget{Kind: model.ConditionTargetHost, Name: "lost.example.com"}, "probe.consecutive_failures"); len(rs) != 0 {
		t.Errorf("没有探测结果时没有读数（不当成恢复）：%+v", rs)
	}
	rs = probeReadings(statuses, snap, model.ConditionTarget{Kind: model.ConditionTargetHost, Name: "other.example.com"}, "probe.consecutive_failures")
	if len(rs) != 1 || rs[0].entityKey != aiops.EntityKey("", "external", "other.example.com") || rs[0].kind != "external" {
		t.Errorf("没有路由的域名落在自身：%+v", rs)
	}
}

func TestService_ProbeCondition(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = routedSnap()
	probes := &fakeProbes{statuses: []model.ProbeHostStatus{{Host: shopHost, Known: true, ConsecutiveFailures: 4}}}
	h.svc.SetProbes(probes)
	ctx := context.Background()
	c, err := h.svc.Create(ctx, probeInput("probe.consecutive_failures", model.ConditionOpAbove, 3), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Threshold.Unit != model.UnitCount || c.Current == nil || !c.Current.Breached || c.Current.Value != 4 {
		t.Errorf("新建后现在一列：%+v %+v", c, c.Current)
	}
	h.advance(30 * time.Second)
	if k := h.sink.kinds(); len(k) == 0 || k[0] != aiops.TransitionCreated || h.sink.risks[0].SubjectKey != aiops.IngressEntityKey("shop/web") {
		t.Errorf("过线就开事件，主体是入口：%v", k)
	}

	for name, mut := range map[string]func(*model.ConditionInput){
		"域名带命名空间": func(in *model.ConditionInput) { in.Target.Namespace = "shop" },
		"域名缺名字":   func(in *model.ConditionInput) { in.Target.Name = "" },
		"来源和指标不配": func(in *model.ConditionInput) { in.Source = model.ConditionSourceMetric },
		"探测指标配了服务": func(in *model.ConditionInput) {
			in.Target = model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "web"}
		},
	} {
		in := probeInput("probe.cert_days_left", model.ConditionOpBelow, 14)
		mut(&in)
		if _, err := h.svc.Create(ctx, in, "alice"); !errors.Is(err, model.ErrConditionInvalid) {
			t.Errorf("%s：期望不合格，实际 %v", name, err)
		}
	}
}

// 证书过期之后剩余天数是负的：「现在」一列照样是整天数
func TestService_ProbeCondition_ExpiredCert(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = routedSnap()
	h.svc.SetProbes(&fakeProbes{statuses: []model.ProbeHostStatus{{Host: shopHost, Known: true, CertKnown: true, CertDaysLeft: -3}}})
	c, err := h.svc.Create(context.Background(), probeInput("probe.cert_days_left", model.ConditionOpBelow, 14), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Current == nil || c.Current.Value != -3 || !c.Current.Breached {
		t.Errorf("过期 3 天：%+v", c.Current)
	}
}

// 回放连续失败：每格全失败时接着累加，有一次成功就清零（格里成功与失败的先后不知道，宁可少算）；证书没有历史，回放不了
func TestPreview_Probe(t *testing.T) {
	h := newHarness(t)
	t0 := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	at := func(i int) string { return t0.Add(time.Duration(i) * 30 * time.Minute).Format(time.RFC3339) }
	probes := &fakeProbes{series: &model.ProbeSeries{Host: shopHost, BucketSeconds: 1800, Points: []model.ProbeSeriesPoint{
		{At: at(1), Count: 10, Failed: 10}, {At: at(0), Count: 10, Failed: 0}, {At: at(2), Count: 10, Failed: 10},
		{At: at(3), Count: 10, Failed: 3}, {At: at(4), Count: 0}, {At: at(5), Count: 10, Failed: 10},
	}}}
	h.svc.SetProbes(probes)
	got, err := h.svc.Preview(context.Background(), probeInput("probe.consecutive_failures", model.ConditionOpAbove, 15))
	if err != nil || !got.Supported || got.FireCount != 1 || got.Fires[0].At != at(2) || got.StepSeconds != 1800 || got.EvaluatedPoints != 5 {
		t.Errorf("连续失败回放：%+v %v", got, err)
	}
	got, err = h.svc.Preview(context.Background(), probeInput("probe.cert_days_left", model.ConditionOpBelow, 14))
	if err != nil || got.Supported || got.UnsupportedReason != model.PreviewNoCertHistory {
		t.Errorf("证书回放不了：%+v %v", got, err)
	}
}
