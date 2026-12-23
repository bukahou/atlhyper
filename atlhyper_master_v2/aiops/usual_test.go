package aiops

import (
	"math"
	"testing"
)

// 平时的范围：EMA ± k·σ（k 与异常检测同一个），σ 有下限，下限不低于 0；冷启动时标 learning
func TestUsualRangeOf(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	cases := []struct {
		name      string
		st        BaselineState
		low, high float64
		learning  bool
	}{
		{"σ 够大时就是 EMA ± 3σ", BaselineState{MetricName: "apm_p99_latency", EMA: 200, Variance: 400, Count: 500}, 140, 260, false},
		{"σ 太小取平时值的 5%", BaselineState{MetricName: "apm_p99_latency", EMA: 200, Variance: 1, Count: 500}, 170, 230, false},
		{"协程数同样至少 5%", BaselineState{MetricName: "runtime_goroutines", EMA: 180, Variance: 0, Count: 500}, 153, 207, false},
		{"链路错误率（0–1）σ 至少 0.005，下限不低于 0", BaselineState{MetricName: "apm_error_rate", EMA: 0.001, Variance: 0, Count: 500}, 0, 0.016, false},
		{"入口错误率（0–100）σ 至少 0.5", BaselineState{MetricName: "error_rate", EMA: 1, Variance: 0, Count: 500}, 0, 2.5, false},
		{"错误日志条数的 σ 至少是平方根：平时九条，来十八条还在范围里", BaselineState{MetricName: "log_error_count", EMA: 9, Variance: 1, Count: 500}, 0, 18, false},
		{"条数多时还是 5% 大", BaselineState{MetricName: "log_warn_count", EMA: 900, Variance: 0, Count: 500}, 765, 1035, false},
		{"平时一条都没有的，一来就算（至少三条另有把关）", BaselineState{MetricName: "log_error_count", EMA: 0, Variance: 0, Count: 500}, 0, 0, false},
		{"冷启动还在学", BaselineState{MetricName: "apm_rps", EMA: 10, Variance: 4, Count: ColdStartMinCount}, 4, 16, true},
		{"累计重启次数不设下限（与异常检测同一个 σ）", BaselineState{MetricName: "restart_count", EMA: 7, Variance: 0, Count: 500}, 7, 7, false},
		{"容器最多重启次数同样不设下限", BaselineState{MetricName: "max_container_restarts", EMA: 20, Variance: 0.25, Count: 500}, 18.5, 21.5, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := c.st
			got := UsualRangeOf(&st)
			if !near(got.Low, c.low) || !near(got.High, c.high) || got.Learning != c.learning || got.EMA != c.st.EMA || got.Samples != c.st.Count {
				t.Errorf("得到 %+v，期望 low=%v high=%v learning=%v", got, c.low, c.high, c.learning)
			}
		})
	}
}
