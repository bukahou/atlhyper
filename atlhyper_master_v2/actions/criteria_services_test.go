package actions

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// perServiceStats 每个服务各有一份统计；errs 里的查失败
type perServiceStats struct {
	stats map[string]*apm.APMService
	errs  map[string]error
	calls int
}

func (f *perServiceStats) ServiceStats(_ context.Context, _, _, service string, _ *string, _, _ time.Time) (*apm.APMService, error) {
	f.calls++
	return f.stats[service], f.errs[service]
}

const (
	checkoutKey = "shop/service/checkout"
	paymentKey  = "shop/service/payment"
)

// twoServiceSnap 一个工作负载背后有两个链路服务（checkout 与 payment）
func twoServiceSnap(available int32, memLimit string) *cluster.ClusterSnapshot {
	s := tracedSnapWith(available, memLimit, "", time.Time{})
	s.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{
		{Namespace: "shop", Service: "checkout", Workload: "db", K8sNamespace: "data"},
		{Namespace: "shop", Service: "payment", Workload: "db", K8sNamespace: "data"}}}
	return s
}

func entityBaseline(key, metric string, ema, variance float64) *aiops.EntityBaseline {
	return &aiops.EntityBaseline{EntityKey: key, States: []*aiops.BaselineState{{EntityKey: key, MetricName: metric, EMA: ema, Variance: variance, Count: 500}}}
}

// twoServiceHarness 两个服务都出过 metric 这一类信号，各有各的平时值；批准、执行完、滚动完成，返回滚动完成的时刻。
// reversed 换信号的先后（条件的先后不该影响结论）
func twoServiceHarness(t *testing.T, signal, state string, checkout, payment float64, stats *perServiceStats) (*harness, *model.ActionPlan, time.Time) {
	t.Helper()
	h := newHarness(t)
	h.incidents.started = h.clock.Add(-time.Hour)
	h.setSnap(twoServiceSnap(2, "512Mi"))
	h.svc.SetCriteriaSources(CriteriaSources{
		Signals: fakeSignals{"inc-1": []*database.AIOpsIncidentSignal{
			{IncidentID: "inc-1", EntityKey: checkoutKey, Metric: signal}, {IncidentID: "inc-1", EntityKey: paymentKey, Metric: signal}}},
		Baselines: fakeBaselines{checkoutKey: entityBaseline(checkoutKey, state, checkout, 0), paymentKey: entityBaseline(paymentKey, state, payment, 0)},
		Services:  stats,
	})
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	services := map[string]bool{}
	for _, c := range p.Criteria {
		if model.IsServiceCriterion(c.Metric) {
			services[c.Service] = true
		}
	}
	if p.Status != model.PlanWatching || len(services) != 2 {
		t.Fatalf("两个服务各有一条条件：%s %+v", p.Status, p.Criteria)
	}
	h.setSnap(twoServiceSnap(2, "1Gi"))
	t1 := h.clock.Add(time.Minute)
	h.tickAt(t1)
	return h, p, t1
}

func latencyOf(name string, p99 float64, spans int64) *apm.APMService {
	return &apm.APMService{Name: name, Namespace: "shop", P99Ms: p99, SpanCount: spans}
}

// 一个工作负载背后两个服务：各按各的读数与各自的平时上沿判，有一个没达标就不算达标（不论它排在前还是后）；都达标才达标
func TestPlan_TwoServicesJudgedSeparately(t *testing.T) {
	const latency, p99 = "apm_high_p99_latency", "apm_p99_latency"
	for name, c := range map[string]struct {
		checkoutBase, paymentBase float64
		checkout, payment         float64
		want                      string
		unmet                     string // 没达标的服务
	}{
		"checkout 慢、payment 正常": {200, 200, 2000, 100, model.PlanRolledBack, "checkout"},
		"checkout 正常、payment 慢": {200, 200, 100, 2000, model.PlanRolledBack, "payment"},
		"都达标，平时值差得多":            {200, 2000, 100, 1900, model.PlanSucceeded, ""},
		"都达标，平时值反过来":            {2000, 200, 1900, 100, model.PlanSucceeded, ""},
	} {
		t.Run(name, func(t *testing.T) {
			stats := &perServiceStats{stats: map[string]*apm.APMService{"checkout": latencyOf("checkout", c.checkout, 500), "payment": latencyOf("payment", c.payment, 500)}}
			h, p, t1 := twoServiceHarness(t, latency, p99, c.checkoutBase, c.paymentBase, stats)
			h.tickAt(t1.Add(10 * time.Minute))
			got := h.get(t, p.ID)
			if got.Status != c.want {
				t.Fatalf("要 %s，得 %s %q", c.want, got.Status, lastCode(got))
			}
			if stats.calls != 2 {
				t.Errorf("每个服务各查一次：%d 次", stats.calls)
			}
			unmet := unmetOf(got)
			if c.unmet == "" {
				if len(unmet) != 0 {
					t.Errorf("都达标没有「没达标的」：%+v", unmet)
				}
				return
			}
			if len(unmet) != 1 || unmet[0].Service != c.unmet || unmet[0].Outcome != model.PlanUnmetNotMet || unmet[0].Metric != model.CriterionServiceP99 ||
				unmet[0].Actual == nil || *unmet[0].Actual != 2000 || unmet[0].Value != 230 {
				t.Errorf("要写清是哪个服务没达标、读到多少、要多少：%+v", unmet)
			}
		})
	}
}

// 错误率同样各判各的
func TestPlan_TwoServicesErrorRate(t *testing.T) {
	stats := &perServiceStats{stats: map[string]*apm.APMService{
		"checkout": {Name: "checkout", Namespace: "shop", SpanCount: 500, ErrorCount: 100},
		"payment":  {Name: "payment", Namespace: "shop", SpanCount: 500}}}
	h, p, t1 := twoServiceHarness(t, "apm_error_rate", "apm_error_rate", 0.001, 0.001, stats)
	h.tickAt(t1.Add(10 * time.Minute))
	got := h.get(t, p.ID)
	if u := unmetOf(got); got.Status != model.PlanRolledBack || len(u) != 1 || u[0].Service != "checkout" || u[0].Actual == nil || *u[0].Actual != 0.2 {
		t.Errorf("checkout 错误率 20%% 没达标 → 改回：%s %+v", got.Status, u)
	}
}

// 一个服务达标、另一个请求太少或查不到：不当成达标，也不改回，写清是哪个
func TestPlan_TwoServicesOneUnjudgeable(t *testing.T) {
	const latency, p99 = "apm_high_p99_latency", "apm_p99_latency"
	for name, c := range map[string]struct {
		stats *perServiceStats
		at    time.Duration
		code  string
		out   string
	}{
		"payment 请求太少": {&perServiceStats{stats: map[string]*apm.APMService{"checkout": latencyOf("checkout", 100, 500), "payment": latencyOf("payment", 100, 5)}},
			10 * time.Minute, model.PlanCodeTooFewRequests, model.PlanUnmetTooFew},
		"payment 一直查不到": {&perServiceStats{stats: map[string]*apm.APMService{"checkout": latencyOf("checkout", 100, 500)}, errs: map[string]error{"payment": errors.New("查询超时")}},
			10*time.Minute + noDataGrace, model.PlanCodeNoData, model.PlanUnmetNoData},
	} {
		t.Run(name, func(t *testing.T) {
			h, p, t1 := twoServiceHarness(t, latency, p99, 200, 200, c.stats)
			before := len(h.cmds.reqs)
			h.tickAt(t1.Add(c.at))
			got := h.get(t, p.ID)
			u := unmetOf(got)
			if got.Status != model.PlanFailed || lastCode(got) != c.code || len(h.cmds.reqs) != before {
				t.Fatalf("%s %q，多下发 %d 条", got.Status, lastCode(got), len(h.cmds.reqs)-before)
			}
			if len(u) != 1 || u[0].Service != "payment" || u[0].Outcome != c.out {
				t.Errorf("要写清是 payment：%+v", u)
			}
		})
	}
}

// 滚动完成与进入观察落在同一秒（步骤的时刻只到秒）：期满照样现查服务指标
func TestPlan_RolloutDoneSameSecondStillQueriesServices(t *testing.T) {
	stats := &perServiceStats{stats: map[string]*apm.APMService{"db-api": {Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 500}}}
	h, _, p := serviceHarness(t, nil)
	h.svc.src.Services = stats
	h.setSnap(tracedSnapWith(2, "1Gi", "", time.Time{}))
	t0 := h.clock
	h.tickAt(t0) // 执行完成的同一秒就看到滚动完成
	if got := h.get(t, p.ID); countCode(got, model.PlanCodeRolloutDone) != 1 {
		t.Fatalf("同一秒滚动完成也记一步：%+v", got.Steps)
	}
	h.tickAt(t0.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded || stats.calls != 1 {
		t.Errorf("期满要现查、达标：%s %q，查了 %d 次", got.Status, lastCode(got), stats.calls)
	}
}

// unmetOf 最后一次下结论时没达标（或没法判）的条件
func unmetOf(p *model.ActionPlan) []model.PlanCriterionResult {
	for i := len(p.Steps) - 1; i >= 0; i-- {
		if len(p.Steps[i].Unmet) > 0 {
			return p.Steps[i].Unmet
		}
	}
	return nil
}
