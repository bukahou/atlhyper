package baseline

import (
	"math"
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/risk"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 统计判断的 σ 与「平时的范围」同一个下限（aiops.UsualSigma）：基线从没波动过时，
// 不再把任何一点变化都当成无穷显著；平时值是 0 的指标下限也是 0，计数类照旧一变就判；
// 累计重启次数不设下限，平时已经很多次的 Pod 再重启 1 次照判
func TestDetect_SigmaFloor(t *testing.T) {
	cases := []struct {
		name          string
		metric        string
		ema, variance float64
		value         float64
		wantAnomaly   bool
		wantDeviation float64
	}{
		{"链路错误率平时 0：100 个请求坏 1 个（1%）不判", "apm_error_rate", 0, 0, 0.01, false, 2},
		{"链路错误率平时 0：100 个请求坏 3 个（3%）判", "apm_error_rate", 0, 0, 0.03, true, 6},
		{"链路错误率平时 0：30 个请求坏 1 个（3.3%）仍判，超过平时上沿 1.5%", "apm_error_rate", 0, 0, 1.0 / 30, true, 1.0 / 30 / 0.005},
		{"链路错误率平时 0：5% 照判（也碰 5% 的硬线）", "apm_error_rate", 0, 0, 0.05, true, 10},
		{"入口错误率（百分数）平时 0：1% 不判", "error_rate", 0, 0, 1, false, 2},
		{"入口错误率（百分数）平时 0：2% 判", "error_rate", 0, 0, 2, true, 4},
		{"P99 平时 100 从没波动：110 不判", "apm_p99_latency", 100, 0, 110, false, 2},
		{"P99 平时 100 从没波动：120 判", "apm_p99_latency", 100, 0, 120, true, 4},
		{"Pod 平时在运行（1）：停了照判", "is_running", 1, 0, 0, true, 20},
		{"重启次数平时 0：变成 1 照判（平时 0 时下限也是 0）", "restart_count", 0, 0, 1, true, aiops.MaxDeviation},
		{"没就绪容器平时 0：变成 1 照判", "not_ready_containers", 0, 0, 1, true, aiops.MaxDeviation},
		{"重启次数平时 6、从没变过：再重启 1 次照判（累计计数不设下限）", "restart_count", 6, 0, 7, true, aiops.MaxDeviation},
		{"重启次数平时 7、从没变过：再重启 1 次照判（累计计数不设下限）", "restart_count", 7, 0, 8, true, aiops.MaxDeviation},
		{"容器最多重启次数平时 20、从没变过：再重启 1 次照判", "max_container_restarts", 20, 0, 21, true, aiops.MaxDeviation},
		{"重启次数近来变过（σ 0.2）：按真实的 σ 判", "restart_count", 7, 0.04, 8, true, 5},
		{"重启次数平时 7、没变：不判", "restart_count", 7, 0, 7, false, 0},
		{"σ 比下限大时不受影响", "cpu_usage", 50, 25, 70, true, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := &aiops.BaselineState{
				EntityKey: "e", MetricName: c.metric,
				EMA: c.ema, Variance: c.variance, Count: aiops.ColdStartMinCount + 1,
			}
			_, res := Detect(st, c.value, 0)
			if res == nil {
				t.Fatal("冷启动已过，应产出结果")
			}
			if res.IsAnomaly != c.wantAnomaly {
				t.Errorf("IsAnomaly=%v，期望 %v（偏离 %.2fσ）", res.IsAnomaly, c.wantAnomaly, res.Deviation)
			}
			if math.Abs(res.Deviation-c.wantDeviation) > 1e-6 {
				t.Errorf("偏离 %.4fσ，期望 %.4fσ", res.Deviation, c.wantDeviation)
			}
		})
	}
}

// 判异常的边界就是「平时的范围」的两端：范围内不判，出了范围就判（同一个 σ、同一个 k）
func TestDetect_AgreesWithUsualRange(t *testing.T) {
	states := []aiops.BaselineState{
		{MetricName: "apm_error_rate", EMA: 0, Variance: 0},
		{MetricName: "apm_error_rate", EMA: 0.01, Variance: 0.0001}, // 上沿 4%，碰不到 5% 的硬线
		{MetricName: "error_rate", EMA: 0.2, Variance: 0},
		{MetricName: "apm_p99_latency", EMA: 200, Variance: 1},
		{MetricName: "apm_rps", EMA: 0.1, Variance: 0},
		{MetricName: "runtime_goroutines", EMA: 180, Variance: 0},
		{MetricName: "cpu_usage", EMA: 50, Variance: 36},
		{MetricName: "restart_count", EMA: 7, Variance: 0.04}, // 累计计数不设下限，按真实的 σ
	}
	for _, s := range states {
		s.EntityKey, s.Count = "e", aiops.ColdStartMinCount+1
		r := aiops.UsualRangeOf(&s)
		judge := func(v float64) bool {
			st := s
			_, res := Detect(&st, v, 0)
			return res.IsAnomaly
		}
		up := r.High - r.EMA
		if judge(r.EMA + 0.999*up) {
			t.Errorf("%s EMA=%v Var=%v：平时上沿 %v 以内的 %v 被判异常", s.MetricName, s.EMA, s.Variance, r.High, r.EMA+0.999*up)
		}
		if !judge(r.EMA + 1.001*up) {
			t.Errorf("%s EMA=%v Var=%v：超过平时上沿 %v 的 %v 没判异常", s.MetricName, s.EMA, s.Variance, r.High, r.EMA+1.001*up)
		}
		if down := r.EMA - r.Low; r.Low > 0 && judge(r.EMA-1.001*down) == aiops.OnlyHigherIsWorse(s.MetricName) {
			t.Errorf("%s EMA=%v Var=%v：低于平时下沿 %v，判异常 = %v；错误率、耗时这几项低了是在好转，不该判", s.MetricName, s.EMA, s.Variance, r.Low, aiops.OnlyHigherIsWorse(s.MetricName))
		}
	}
}

// 零值快速通道：连续 10 个 0 之后的第一个非 0 值照旧结束冷启动、当场判，判的时候同样用 σ 下限
func TestDetect_ZeroFastTrackUsesSigmaFloor(t *testing.T) {
	zeros := func(metric string) *aiops.BaselineState {
		st := &aiops.BaselineState{EntityKey: "e", MetricName: metric}
		for i := 0; i < aiops.ColdStartZeroFastTrack; i++ {
			Detect(st, 0, int64(i))
		}
		return st
	}

	st := zeros("apm_error_rate")
	_, res := Detect(st, 0.01, 100)
	if res == nil {
		t.Fatal("快速通道应当场判")
	}
	if res.IsAnomaly {
		t.Errorf("错误率平时 0，1%% 不应判异常（偏离 %.2fσ）", res.Deviation)
	}
	if st.Count <= int64(aiops.ColdStartMinCount) {
		t.Errorf("快速通道照旧结束冷启动，Count=%d", st.Count)
	}
	if _, res := Detect(st, 0.05, 101); res == nil || !res.IsAnomaly {
		t.Errorf("冷启动结束后 5%% 应判异常：%+v", res)
	}

	if _, res := Detect(zeros("restart_count"), 1, 100); res == nil || !res.IsAnomaly || res.Deviation != aiops.MaxDeviation {
		t.Errorf("重启次数平时 0，变成 1 照旧判（此前从未波动）：%+v", res)
	}
}

// 从快照一路串到风险分：错误率平时一直是 0 的服务，请求够数的窗口里出 1 个错不再判异常、不再推高本地风险；
// 错误率真的升上去照判，风险分的算法本身不变
func TestServiceErrorRate_FlatZeroOneErrorThroughRisk(t *testing.T) {
	m := NewStateManager(newFakeBaselineRepo())
	key := aiops.EntityKey("shop", "service", "api")
	round := func(spans int64, successRate float64) []*aiops.AnomalyResult {
		otel := &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Name: "api", Namespace: "shop", SpanCount: spans, SuccessRate: successRate, P99Ms: 120, RPS: float64(spans) / 900},
		}}
		return m.Update(clusterA, extractAPMMetrics(otel))
	}
	for i := 0; i < aiops.ColdStartMinCount+20; i++ {
		round(100, 1) // 平时一个错都没有：EMA 0、σ 0
	}

	cases := []struct {
		name        string
		successRate float64
		wantAnomaly bool
	}{
		{"100 个请求坏 1 个（1%）", 0.99, false},
		{"100 个请求坏 4 个（4%）", 0.96, true},
	}
	for _, c := range cases {
		results := round(100, c.successRate)
		res := findResult(results, key, "apm_error_rate")
		if res == nil {
			t.Fatalf("%s：请求够数，应有错误率的判定", c.name)
		}
		if res.IsAnomaly != c.wantAnomaly {
			t.Errorf("%s：IsAnomaly=%v，期望 %v（偏离 %.2fσ）", c.name, res.IsAnomaly, c.wantAnomaly, res.Deviation)
		}
		local := risk.ComputeLocalRisks(results, risk.DefaultRiskConfig())[key]
		if (local > 0) != c.wantAnomaly {
			t.Errorf("%s：本地风险 %.3f，期望有=%v", c.name, local, c.wantAnomaly)
		}
	}
}

// 从快照一路串到风险分：累计重启次数平时已经很多（≥ 7）且一直没变的 Pod，再重启 1 次两项累计计数照判、推高本地风险
func TestPodRestarts_StableHighCountStillJudged(t *testing.T) {
	m := NewStateManager(newFakeBaselineRepo())
	key := aiops.EntityKey("shop", "pod", "api-0")
	round := func(restarts int32) []*aiops.AnomalyResult {
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
			makePod("shop", "api-0", "Running", restarts, makeContainer("app", "running", "", true, restarts, "")),
		}}
		return m.Update(clusterA, extractPodMetrics(snap))
	}
	for i := 0; i < aiops.ColdStartMinCount+20; i++ {
		round(7)
	}
	results := round(8)
	for _, metric := range []string{"restart_count", "max_container_restarts"} {
		res := findResult(results, key, metric)
		if res == nil {
			t.Fatalf("%s：冷启动已过，应有判定", metric)
		}
		if !res.IsAnomaly {
			t.Errorf("%s：平时 7 次再重启 1 次应判异常（偏离 %.2fσ）", metric, res.Deviation)
		}
	}
	if local := risk.ComputeLocalRisks(results, risk.DefaultRiskConfig())[key]; local <= 0 {
		t.Errorf("再重启 1 次应推高本地风险，实际 %.3f", local)
	}
}
