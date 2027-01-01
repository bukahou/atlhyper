package baseline

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 服务错误率在请求少的窗口里怎么判：统计通道（EMA + 3σ）与 5% 的硬线都要请求够 aiops.MinServiceRequests 个，
// 不够时这一轮不学、不判；超过 15% 的确定性判定不看请求数。从快照提取一路串到判定
func TestServiceErrorRate_FewRequestsNotLearnedOrJudged(t *testing.T) {
	m := NewStateManager(newFakeBaselineRepo())
	key := aiops.EntityKey("shop", "service", "api")
	round := func(spans int64, successRate float64) (stat, det *aiops.AnomalyResult) {
		otel := &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Name: "api", Namespace: "shop", SpanCount: spans, SuccessRate: successRate, P99Ms: 120, RPS: float64(spans) / 900},
		}}
		return findResult(m.Update(clusterA, extractAPMMetrics(otel)), key, "apm_error_rate"),
			findResult(ExtractOTelDeterministicAnomalies(otel), key, "apm_high_error_rate")
	}
	errorRateCount := func() int64 {
		for _, st := range m.GetStates(clusterA, key).States {
			if st.MetricName == "apm_error_rate" {
				return st.Count
			}
		}
		return 0
	}

	// 平时：请求够，错误率在 1%–2% 之间
	for i := 0; i < aiops.ColdStartMinCount+50; i++ {
		round(100, 0.99-0.01*float64(i%2))
	}
	learned := errorRateCount()

	cases := []struct {
		name        string
		spans       int64
		successRate float64
		wantStat    bool // 统计通道（含 5% 的硬线）出结果
		wantBreach  bool // 碰到 5% 的硬线
		wantDet     bool // 超过 15% 的确定性判定
	}{
		{"2 个请求坏 1 个（50%）：只有超过 15% 那条判", 2, 0.5, false, false, true},
		{"20 个请求坏 2 个（10%）：三条都不判", 20, 0.9, false, false, false},
		{"30 个请求坏 3 个（10%）：统计通道判，碰到 5% 的硬线", aiops.MinServiceRequests, 0.9, true, true, false},
	}
	for _, c := range cases {
		before := errorRateCount()
		stat, det := round(c.spans, c.successRate)
		if (stat != nil) != c.wantStat {
			t.Errorf("%s：统计通道结果 %+v，期望有=%v", c.name, stat, c.wantStat)
		}
		if stat != nil && stat.AbsoluteBreach != c.wantBreach {
			t.Errorf("%s：碰到 5%% 硬线=%v，期望 %v", c.name, stat.AbsoluteBreach, c.wantBreach)
		}
		if (det != nil) != c.wantDet {
			t.Errorf("%s：超过 15%% 的判定 %+v，期望有=%v", c.name, det, c.wantDet)
		}
		if learned := errorRateCount() - before; (learned == 1) != c.wantStat {
			t.Errorf("%s：这一轮学进基线 %d 个点", c.name, learned)
		}
	}
	if learned < int64(aiops.ColdStartMinCount) {
		t.Fatalf("前置条件：平时阶段应学满冷启动，实际 %d 个点", learned)
	}
}
