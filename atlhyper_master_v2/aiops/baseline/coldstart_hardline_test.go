package baseline

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// breachRun 从一个新指标的第一个点起按 times 依次喂 values（同长），返回第一次出结果时的时刻（-1 = 没出）与那一次的结果
func breachRun(metric string, times []int64, values []float64) (int64, *aiops.AnomalyResult) {
	st := &aiops.BaselineState{EntityKey: "_cluster/node/node-a", MetricName: metric}
	for i, at := range times {
		if _, res := Detect(st, values[i], at); res != nil {
			return at, res
		}
	}
	return -1, nil
}

// every 从 0 起每 step 秒一个点、共 n 个，值都是 v
func every(step int64, n int, v float64) ([]int64, []float64) {
	times, values := make([]int64, n), make([]float64, n)
	for i := range n {
		times[i], values[i] = int64(i)*step, v
	}
	return times, values
}

// 冷启动期持续超硬线：从第一个点起算，过了防抖（3 个点、跨 60 秒）就报，不再等学满 100 个点
func TestDetect_ColdStartHardLine_SustainedReportsAfterDebounce(t *testing.T) {
	for name, tc := range map[string]struct {
		step int64
		want int64
	}{
		"每 5 秒":  {5, 60},
		"每 10 秒": {10, 60},
		"每 30 秒": {30, 60},
		"每 60 秒": {60, 120},
	} {
		t.Run(name, func(t *testing.T) {
			times, values := every(tc.step, 30, 95)
			at, res := breachRun("cpu_usage", times, values)
			if at != tc.want {
				t.Fatalf("首报在第 %d 秒，应在第 %d 秒", at, tc.want)
			}
			if !res.IsAnomaly || !res.AbsoluteBreach || res.Deviation != 0 || res.Baseline != 90 {
				t.Errorf("冷启动期的触线结果：%+v", res)
			}
			if want := absoluteBreachScore(95, 90); res.Score != want {
				t.Errorf("分数 %v，应与学满后触线同一个算法（%v）", res.Score, want)
			}
		})
	}
}

// 短暂的高值（启动时几十秒的正常高负载）不报；正好在线上算超线、差一点不算
func TestDetect_ColdStartHardLine_ShortOrBelowSilent(t *testing.T) {
	short := func(highFor int64) ([]int64, []float64) {
		times, values := every(5, 60, 20)
		for i, at := range times {
			if at <= highFor {
				values[i] = 100
			}
		}
		return times, values
	}
	for name, highFor := range map[string]int64{"满载 20 秒后回落": 20, "满载 45 秒后回落": 45, "满载 55 秒后回落": 55} {
		t.Run(name, func(t *testing.T) {
			times, values := short(highFor)
			if at, res := breachRun("cpu_usage", times, values); res != nil {
				t.Errorf("短暂高值不应报，第 %d 秒报了 %+v", at, res)
			}
		})
	}
	times, values := every(10, 20, 89.9)
	if at, res := breachRun("cpu_usage", times, values); res != nil {
		t.Errorf("一直在线下不应报，第 %d 秒报了", at)
	}
	times, values = every(10, 20, 90)
	if at, _ := breachRun("cpu_usage", times, values); at != 60 {
		t.Errorf("正好在线上算超线，首报应在第 60 秒，实际 %d", at)
	}
}

// 中途回落、断开太久都从头数；同一时刻再到的点、时刻倒退的点不算新的一点
func TestDetect_ColdStartHardLine_StreakResets(t *testing.T) {
	cases := map[string]struct {
		times  []int64
		values []float64
		want   int64
	}{
		"回落一次从头数": {
			times:  []int64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120},
			values: []float64{95, 95, 95, 95, 95, 20, 95, 95, 95, 95, 95, 95, 95},
			want:   120, // 第 60 秒重新开始
		},
		"断开超过 90 秒从头数": {
			times:  []int64{0, 10, 200, 210, 220, 230, 240, 250, 260},
			values: []float64{95, 95, 95, 95, 95, 95, 95, 95, 95},
			want:   260,
		},
		"断开 90 秒以内接着数": {
			times:  []int64{0, 10, 90},
			values: []float64{95, 95, 95},
			want:   90,
		},
		"同一时刻再到的不算新的一点": {
			times:  []int64{0, 0, 0, 60, 70},
			values: []float64{95, 95, 95, 95, 95},
			want:   70,
		},
		"时刻倒退的不算新的一点": {
			times:  []int64{0, 50, 40, 60, 70},
			values: []float64{95, 95, 95, 95, 95},
			want:   60, // 0、50、60 三个点
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if at, _ := breachRun("cpu_usage", tc.times, tc.values); at != tc.want {
				t.Errorf("首报在第 %d 秒，应在第 %d 秒", at, tc.want)
			}
		})
	}
}

// 统计检测仍等学满：没有硬线的指标、硬线以下的大偏离，冷启动期照旧不报
func TestDetect_ColdStartHardLine_StatisticalStillWaits(t *testing.T) {
	times, values := every(10, aiops.ColdStartMinCount, 5)
	for i := range values {
		if i >= 20 {
			values[i] = 80 // 远离此前的 5%，但没到 90% 的硬线
		}
	}
	if at, res := breachRun("cpu_usage", times, values); res != nil {
		t.Errorf("硬线以下的偏离冷启动期不报，第 %d 秒报了 %+v", at, res)
	}
	times, values = every(10, aiops.ColdStartMinCount, 1e6)
	if at, res := breachRun("apm_rps", times, values); res != nil {
		t.Errorf("没有硬线的指标冷启动期不报，第 %d 秒报了 %+v", at, res)
	}
}

// 阳性对照：零值快速通道照旧——连续 10 个 0 之后第一个超线点当场按学满后的规则判，不等防抖
func TestDetect_ColdStartHardLine_ZeroFastTrackUnchanged(t *testing.T) {
	times, values := every(10, 30, 0)
	for i := aiops.ColdStartZeroFastTrack; i < len(values); i++ {
		values[i] = 95
	}
	at, res := breachRun("cpu_usage", times, values)
	if want := int64(aiops.ColdStartZeroFastTrack) * 10; at != want {
		t.Fatalf("快速通道：第一个非 0 点（第 %d 秒）就判，实际 %d", want, at)
	}
	if !res.AbsoluteBreach || res.Deviation == 0 {
		t.Errorf("快速通道走学满后的判定（有统计偏离）：%+v", res)
	}
}

// 阳性对照：学满之后的硬线照旧当场判，不防抖
func TestDetect_ColdStartHardLine_LearnedUnchanged(t *testing.T) {
	st := &aiops.BaselineState{EntityKey: "e", MetricName: "cpu_usage", EMA: 30, Variance: 25, Count: aiops.ColdStartMinCount + 1}
	_, res := Detect(st, 95, 0)
	if res == nil || !res.AbsoluteBreach || !res.IsAnomaly {
		t.Fatalf("学满后单个超线点当场判：%+v", res)
	}
}
