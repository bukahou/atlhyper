package actions

import (
	"context"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

type fakeSignals map[string][]*database.AIOpsIncidentSignal

func (f fakeSignals) GetSignals(_ context.Context, id string) ([]*database.AIOpsIncidentSignal, error) {
	return f[id], nil
}

type fakeBaselines map[string]*aiops.EntityBaseline

func (f fakeBaselines) GetBaseline(_, key string) *aiops.EntityBaseline { return f[key] }

// fakeServiceStats 记下每次现查的时间段
type fakeServiceStats struct {
	mu      sync.Mutex
	windows [][2]time.Time
	stats   *apm.APMService
}

func (f *fakeServiceStats) ServiceStats(_ context.Context, _, _, _ string, _ *string, from, to time.Time) (*apm.APMService, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.windows = append(f.windows, [2]time.Time{from, to})
	return f.stats, nil
}

const svcKey = "data/service/db-api"

// tracedSnap deploySnap 加上链路里的服务 db-api（采集器标的 Deployment 是 db），与一个属于 db 的 Pod
func tracedSnap(available int32, termReason string, termAt time.Time) *cluster.ClusterSnapshot {
	return tracedSnapWith(available, "512Mi", termReason, termAt)
}

func tracedSnapWith(available int32, memLimit, termReason string, termAt time.Time) *cluster.ClusterSnapshot {
	s := deploySnap(available, memLimit)
	s.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "data", Service: "db-api", Workload: "db"}}}
	s.ReplicaSets = []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "db-7f", Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}}}
	c := cluster.PodContainerDetail{Name: "postgres"}
	if termReason != "" {
		c.LastTerminationReason, c.LastTerminationTime = termReason, termAt.UTC().Format(time.RFC3339)
	}
	s.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-7f-a", Namespace: "data", OwnerKind: "ReplicaSet", OwnerName: "db-7f"}, Containers: []cluster.PodContainerDetail{c}}}
	return s
}

func baseline(metric string, ema, variance float64, count int64) *aiops.EntityBaseline {
	return &aiops.EntityBaseline{EntityKey: svcKey, States: []*aiops.BaselineState{{EntityKey: svcKey, MetricName: metric, EMA: ema, Variance: variance, Count: count}}}
}

func findCriterion(p *model.ActionPlan, metric string) *model.PlanCriterion {
	for i := range p.Criteria {
		if p.Criteria[i].Metric == metric {
			return &p.Criteria[i]
		}
	}
	return nil
}

// 成功条件由后端按事件里出过的信号加：被 OOM 杀 → 不再被杀；延迟 / 错误率异常 → 回到平时上沿（EMA + 3σ，σ 有下限）；
// 基线冷启动或认不出服务 → 不加服务条件并写明；不挂事件的改内存 → 不再被杀
func TestCriteriaFor(t *testing.T) {
	start := time.Date(2026, 12, 4, 11, 40, 0, 0, time.UTC)
	latency := []*database.AIOpsIncidentSignal{{IncidentID: "inc-1", EntityKey: svcKey, Metric: "apm_high_p99_latency"}}
	errs := []*database.AIOpsIncidentSignal{{IncidentID: "inc-1", EntityKey: svcKey, Metric: "apm_error_rate"}}
	for name, c := range map[string]struct {
		snap      *cluster.ClusterSnapshot
		signals   []*database.AIOpsIncidentSignal
		baselines fakeBaselines
		detached  bool
		change    *model.PlanChange
		check     func(t *testing.T, p *model.ActionPlan)
	}{
		"事件开始后被 OOM 杀": {snap: tracedSnap(2, "OOMKilled", start.Add(time.Minute)), change: memChange("1Gi"), check: func(t *testing.T, p *model.ActionPlan) {
			if c := findCriterion(p, model.CriterionOOMKills); c == nil || c.Op != "eq" || c.Value != 0 || c.Source != model.CriterionSourceIncident {
				t.Errorf("要有「不再被 OOM 杀」：%+v", p.Criteria)
			}
			if p.WatchFrom != model.WatchFromExecuted || len(p.Criteria) != 3 {
				t.Errorf("没有服务条件时从执行完成起盯：%s %+v", p.WatchFrom, p.Criteria)
			}
		}},
		"OOM 在事件开始前": {snap: tracedSnap(2, "OOMKilled", start.Add(-time.Hour)), change: memChange("1Gi"), check: func(t *testing.T, p *model.ActionPlan) {
			if findCriterion(p, model.CriterionOOMKills) != nil {
				t.Errorf("事件开始前的 OOM 不算：%+v", p.Criteria)
			}
		}},
		"延迟异常": {snap: tracedSnap(2, "", time.Time{}), signals: latency, baselines: fakeBaselines{svcKey: baseline("apm_p99_latency", 200, 400, 500)},
			change: scaleChange(3), check: func(t *testing.T, p *model.ActionPlan) {
				c := findCriterion(p, model.CriterionServiceP99)
				if c == nil || c.Op != "lte" || c.Value != 260 || c.Baseline != 200 || c.Service != "db-api" || c.EntityKey != svcKey || c.MinSamples != 30 || c.Source != model.CriterionSourceIncident {
					t.Errorf("P99 回到平时上沿 200+3×20：%+v", c)
				}
				if p.WatchFrom != model.WatchFromRolloutDone || p.CriteriaNote != "" {
					t.Errorf("有服务条件时从滚动完成起盯：%s %q", p.WatchFrom, p.CriteriaNote)
				}
			}},
		"延迟基线从没波动": {snap: tracedSnap(2, "", time.Time{}), signals: latency, baselines: fakeBaselines{svcKey: baseline("apm_p99_latency", 200, 0, 500)},
			change: scaleChange(3), check: func(t *testing.T, p *model.ActionPlan) {
				if c := findCriterion(p, model.CriterionServiceP99); c == nil || c.Value != 230 {
					t.Errorf("σ 至少取 EMA 的 5%%（上沿 200+3×10）：%+v", c)
				}
			}},
		"错误率异常": {snap: tracedSnap(2, "", time.Time{}), signals: errs, baselines: fakeBaselines{svcKey: baseline("apm_error_rate", 0.001, 0, 300)},
			change: scaleChange(3), check: func(t *testing.T, p *model.ActionPlan) {
				if c := findCriterion(p, model.CriterionServiceErrorRate); c == nil || c.Value != 0.016 || c.Service != "db-api" {
					t.Errorf("错误率 σ 至少 0.005（上沿 0.001+3×0.005）：%+v", c)
				}
			}},
		"基线冷启动": {snap: tracedSnap(2, "", time.Time{}), signals: latency, baselines: fakeBaselines{svcKey: baseline("apm_p99_latency", 200, 400, 50)},
			change: scaleChange(3), check: func(t *testing.T, p *model.ActionPlan) {
				if findCriterion(p, model.CriterionServiceP99) != nil || p.CriteriaNote != model.CriteriaNoteBaselineCold || p.WatchFrom != model.WatchFromExecuted {
					t.Errorf("冷启动只看副本与重启并写明：%+v %q %s", p.Criteria, p.CriteriaNote, p.WatchFrom)
				}
			}},
		"认不出服务": {snap: deploySnap(2, "512Mi"), signals: latency, change: scaleChange(3), check: func(t *testing.T, p *model.ActionPlan) {
			if findCriterion(p, model.CriterionServiceP99) != nil || p.CriteriaNote != model.CriteriaNoteNoService {
				t.Errorf("认不出服务时写明：%+v %q", p.Criteria, p.CriteriaNote)
			}
		}},
		"不挂事件改内存": {snap: deploySnap(2, "512Mi"), detached: true, change: memChange("1Gi"), check: func(t *testing.T, p *model.ActionPlan) {
			if c := findCriterion(p, model.CriterionOOMKills); c == nil || c.Source != model.CriterionSourceChange {
				t.Errorf("改内存要有「不再被 OOM 杀」：%+v", p.Criteria)
			}
		}},
		"不挂事件调副本": {snap: deploySnap(2, "512Mi"), detached: true, change: scaleChange(3), check: func(t *testing.T, p *model.ActionPlan) {
			if len(p.Criteria) != 2 || p.Criteria[0].Source != model.CriterionSourceDefault {
				t.Errorf("只有默认的两条：%+v", p.Criteria)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.incidents.started = start
			h.snaps.snap = c.snap
			h.svc.SetCriteriaSources(CriteriaSources{Signals: fakeSignals{"inc-1": c.signals}, Baselines: c.baselines, Services: &fakeServiceStats{}})
			var p *model.ActionPlan
			if c.detached {
				var err error
				if p, err = h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceManual, *c.change, "alice"); err != nil {
					t.Fatal(err)
				}
			} else {
				p = h.propose(t, c.change)
			}
			c.check(t, p)
		})
	}
}

// 服务指标对的哪个服务：按条件记着的服务实体键（带环境时只看那个环境）；键认不出时按方案目标的命名空间
func TestServiceOfCriterion(t *testing.T) {
	plan := &model.ActionPlan{Change: model.PlanChange{Target: model.PlanTarget{Namespace: "shop-k8s"}}}
	ns, env := serviceOfCriterion(plan, model.PlanCriterion{EntityKey: aiops.ServiceKey("shop", "api", "prod"), Service: "api"})
	if ns != "shop" || env == nil || *env != "prod" {
		t.Errorf("带环境的键：%q %v", ns, env)
	}
	if ns, env := serviceOfCriterion(plan, model.PlanCriterion{EntityKey: "shop/service/api", Service: "api"}); ns != "shop" || env != nil {
		t.Errorf("不带环境的键：%q %v", ns, env)
	}
	if ns, env := serviceOfCriterion(plan, model.PlanCriterion{Service: "api"}); ns != "shop-k8s" || env != nil {
		t.Errorf("没有键：按方案目标的命名空间：%q %v", ns, env)
	}
}

// 服务的命名空间（shop）与改动对象所在的 K8s 命名空间（data）不同：按 K8s 落点认出改动对象背后的链路服务
// （命名空间、服务名、环境），条件盯的是带环境的那个服务实体，观察时按它的命名空间与环境现查
func TestCriteriaFor_ServiceNamespaceDiffers(t *testing.T) {
	start := time.Date(2026, 12, 4, 11, 40, 0, 0, time.UTC)
	key := aiops.ServiceKey("shop", "db-api", "dev")
	snap := tracedSnap(2, "", time.Time{})
	snap.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Namespace: "shop", Name: "db-api", Environment: "dev", K8sNamespace: "data", WorkloadKind: "Deployment", WorkloadName: "db"},
		{Namespace: "shop", Name: "db-api", Environment: "prod", K8sNamespace: "data-prod", WorkloadKind: "Deployment", WorkloadName: "db"},
	}}
	signals := []*database.AIOpsIncidentSignal{
		{IncidentID: "inc-1", EntityKey: key, Metric: "apm_high_p99_latency"},
		{IncidentID: "inc-1", EntityKey: aiops.ServiceKey("shop", "db-api", "prod"), Metric: "apm_error_rate"}, // 另一个环境的，不是这个对象背后的
	}
	b := &aiops.EntityBaseline{EntityKey: key, States: []*aiops.BaselineState{{EntityKey: key, MetricName: "apm_p99_latency", EMA: 200, Variance: 400, Count: 500}}}
	h := newHarness(t)
	h.incidents.started = start
	h.snaps.snap = snap
	h.svc.SetCriteriaSources(CriteriaSources{Signals: fakeSignals{"inc-1": signals}, Baselines: fakeBaselines{key: b}, Services: &fakeServiceStats{}})
	p := h.propose(t, scaleChange(3))
	c := findCriterion(p, model.CriterionServiceP99)
	if c == nil || c.EntityKey != key || c.Service != "db-api" || c.Value != 260 {
		t.Fatalf("盯 shop 里 dev 的 db-api：%+v（%q）", p.Criteria, p.CriteriaNote)
	}
	if findCriterion(p, model.CriterionServiceErrorRate) != nil {
		t.Errorf("prod 的信号不是这个对象背后的服务：%+v", p.Criteria)
	}
	if ns, env := serviceOfCriterion(p, *c); ns != "shop" || env == nil || *env != "dev" {
		t.Errorf("观察时按服务的命名空间与环境现查：%q %v", ns, env)
	}
}

// 上线之前建好、正在观察的方案：条件里记的实体键与服务名照旧现查（观察期不再反查，读法与以前相同）
func TestServiceOfCriterion_PlanFromBefore(t *testing.T) {
	p := &model.ActionPlan{Change: model.PlanChange{Target: model.PlanTarget{Namespace: "data", Kind: "Deployment", Name: "db"}}}
	if ns, env := serviceOfCriterion(p, model.PlanCriterion{Metric: model.CriterionServiceP99, EntityKey: svcKey, Service: "db-api"}); ns != "data" || env != nil {
		t.Errorf("以前建的（不带环境的键）：%q %v", ns, env)
	}
}
