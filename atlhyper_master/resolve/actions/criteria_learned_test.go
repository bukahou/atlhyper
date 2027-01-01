package actions

import (
	"testing"

	aiopsbaseline "AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// stateBaselines 用引擎的基线状态管理器当 BaselineReader（与装配时同一个读法）
type stateBaselines struct{ sm *aiopsbaseline.StateManager }

func (s stateBaselines) GetBaseline(clusterID, key string) *aiops.EntityBaseline {
	return s.sm.GetStates(clusterID, key)
}

// 低流量服务：一阵真实请求（P99 上百毫秒）之后几个小时只有零星的健康检查（每 15 分钟两个、0.28 毫秒）。
// 基线从快照学（每轮一个点），方案成功条件取它的平时上沿；真实流量回到平时的水平时要判达标，
// 不能因为上沿被健康检查压到 1 毫秒而必然判没达标、把改动改回
func TestServiceP99Upper_LearnedFromRealTraffic(t *testing.T) {
	sm := aiopsbaseline.NewStateManager(nil)
	feed := func(rounds int, spans int64, p99 func(i int) float64) {
		for i := 0; i < rounds; i++ {
			otel := &cluster.OTelSnapshot{APMServices: []apm.APMService{
				{Name: "db-api", Namespace: "data", SpanCount: spans, SuccessRate: 1, P99Ms: p99(i), RPS: float64(spans) / 900},
			}}
			sm.Update("c1", aiopsbaseline.ExtractMetrics("c1", &cluster.ClusterSnapshot{}, otel))
		}
	}
	real := []float64{100, 120, 140, 160, 180}
	feed(200, 70, func(i int) float64 { return real[i%len(real)] })
	feed(600, 2, func(int) float64 { return 0.28 })

	s := &PlanService{src: CriteriaSources{Baselines: stateBaselines{sm}}}
	base, upper, ok := s.usualUpper("c1", svcKey, aiops.MetricAPMP99Latency)
	if !ok {
		t.Fatal("学了 200 轮真实流量，应已过冷启动")
	}
	if base < 100 || upper < 180 {
		t.Errorf("平时值与上沿应来自真实请求：base=%.2f upper=%.0f", base, upper)
	}
	c := model.PlanCriterion{Metric: model.CriterionServiceP99, Op: "lte", Value: upper, MinSamples: minServiceSamples}
	if got := JudgeCriterion(c, Reading{Value: 170, Known: true, Samples: 60}, true); got != OutcomeMet {
		t.Errorf("真实流量回到平时的水平（P99 170 毫秒、60 个请求）应判达标：上沿 %.0f，结果 %v", upper, got)
	}
	if got := JudgeCriterion(c, Reading{Value: 2000, Known: true, Samples: 60}, true); got != OutcomeNotMet {
		t.Errorf("仍然很慢（2 秒）应判没达标：上沿 %.0f，结果 %v", upper, got)
	}
}

// 判定窗口的请求门槛与基线学 P99 的门槛是同一个数：上沿学自哪种窗口，就拿同一种窗口来判
func TestMinServiceSamples_SameAsBaseline(t *testing.T) {
	if minServiceSamples != aiops.MinServiceRequests {
		t.Errorf("判定门槛 %d，基线门槛 %d", minServiceSamples, aiops.MinServiceRequests)
	}
}
