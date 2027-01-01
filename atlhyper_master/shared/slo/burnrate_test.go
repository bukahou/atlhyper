package slo

import (
	"math"
	"testing"
)

func almost(a, b float64) bool { return math.Abs(a-b) < 0.01 }

// 燃烧率 = 实际错误率 ÷ 允许错误率。
// 归一化后跨服务可比：1× 表示正好在窗口结束时用完预算，14.4× 表示 1 小时烧掉 2% 月度预算。
func TestBurnRateOfCounts(t *testing.T) {
	cases := []struct {
		name       string
		total, bad int64
		target     float64 // 目标可用率（%）
		want       float64
	}{
		{"错误率正好等于预算", 1000, 5, 99.5, 1},
		{"烧得比预算快 3 倍", 1000, 15, 99.5, 3},
		{"零错误", 1000, 0, 99.5, 0},
		{"14.4 倍（Google 呼叫线）", 1000, 72, 99.5, 14.4},
		{"目标 99%，错误 2%", 100, 2, 99, 2},
		// 目标 100% 时不存在错误预算：任何错误都是无穷大的燃烧率，
		// 但返回 Inf 会污染前端渲染，用 0 错误 → 0，有错误 → 一个明确的上限值
		{"目标 100% 且无错误", 1000, 0, 100, 0},
		{"没有请求", 0, 0, 99.5, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := BurnRateOfCounts(c.total, c.bad, c.target); !almost(got, c.want) {
				t.Errorf("BurnRateOfCounts(%v, %v, %v) = %v, want %v", c.total, c.bad, c.target, got, c.want)
			}
		})
	}
}

func TestCalculateBurnRate_ZeroBudget(t *testing.T) {
	// 目标 100% + 有错误：没有预算可烧，返回上限值而非 +Inf
	got := BurnRateOfCounts(1000, 1, 100)
	if math.IsInf(got, 0) || got <= 0 {
		t.Errorf("目标 100%% 有错误时应返回有限的上限值，得到 %v", got)
	}
	if got != maxBurnRate {
		t.Errorf("= %v，期望上限 %v", got, maxBurnRate)
	}
}

// 错误预算改用事件计数口径：允许错多少个、已经错了多少个。
// 比「剩余 82.3%」直观得多，且分子分母都能显示在面板上。
func TestCalculateErrorBudget(t *testing.T) {
	cases := []struct {
		name             string
		total, bad       int64
		target           float64
		wantAllowed      int64
		wantConsumed     int64
		wantRemainingPct float64
	}{
		{"1420 请求 / 目标 99.5% / 错 1 个", 1420, 1, 99.5, 7, 1, 85.71},
		{"预算刚好用完", 1000, 5, 99.5, 5, 5, 0},
		{"超支", 1000, 10, 99.5, 5, 10, -100},
		{"零错误", 1000, 0, 99.5, 5, 0, 100},
		{"无流量", 0, 0, 99.5, 0, 0, 100},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := CalculateErrorBudget(c.total, c.bad, c.target)
			if b.AllowedEvents != c.wantAllowed {
				t.Errorf("AllowedEvents = %d, want %d", b.AllowedEvents, c.wantAllowed)
			}
			if b.ConsumedEvents != c.wantConsumed {
				t.Errorf("ConsumedEvents = %d, want %d", b.ConsumedEvents, c.wantConsumed)
			}
			if !almost(b.RemainingPct, c.wantRemainingPct) {
				t.Errorf("RemainingPct = %v, want %v", b.RemainingPct, c.wantRemainingPct)
			}
		})
	}
}

// 超支不应无限放大：-100% 是显示下限，否则进度条没法画。
func TestCalculateErrorBudget_OverspendClamped(t *testing.T) {
	b := CalculateErrorBudget(1000, 500, 99.5)
	if b.RemainingPct != -100 {
		t.Errorf("严重超支应钳到 -100%%，得到 %v", b.RemainingPct)
	}
	// 但真实计数不钳 —— 面板要显示「允许 5 个，实际错了 500 个」
	if b.ConsumedEvents != 500 || b.AllowedEvents != 5 {
		t.Errorf("事件计数不应被钳: allowed=%d consumed=%d", b.AllowedEvents, b.ConsumedEvents)
	}
}

// 多窗口判定：每个窗口有自己的阈值，超过即标记。
func TestBurnRateStatus(t *testing.T) {
	cases := []struct {
		window string
		rate   float64
		want   string
	}{
		{"1h", 20, "crit"},   // > 14.4
		{"1h", 10, "good"},   // 1h 窗口只有 crit 一档
		{"1h", 14.4, "good"}, // 恰好等于阈值不算超
		{"6h", 8, "warn"},    // > 6
		{"6h", 3, "good"},
		{"6h", 6, "good"},
		{"24h", 4, "warn"},  // > 3
		{"3d", 1.5, "warn"}, // > 1
		{"3d", 0.5, "good"},
	}
	for _, c := range cases {
		t.Run(c.window, func(t *testing.T) {
			rate, _ := decimalRat(c.rate)
			if got := burnRateStatus(c.window, rate); got != c.want {
				t.Errorf("burnRateStatus(%s, %v) = %q, want %q", c.window, c.rate, got, c.want)
			}
		})
	}
}

// 预算耗尽预估：按当前燃烧率，还有多久烧完剩余预算；没在烧、已用完时不给
func TestEstimateExhaustHours(t *testing.T) {
	// 窗口 7 天 = 168 小时，剩 50% 预算，燃烧率 2× → 168 × 0.5 / 2 = 42 小时
	if got, ok := EstimateExhaustHours(50, 2, 7); !ok || !almost(got, 42) {
		t.Errorf("= %v %v, want 42", got, ok)
	}
	// 燃烧率 <= 1 时窗口内烧不完：不给
	for _, rate := range []float64{0, 0.5, 1} {
		if got, ok := EstimateExhaustHours(50, rate, 7); ok {
			t.Errorf("燃烧率 %v 没在烧，不该给多久用完，得到 %v", rate, got)
		}
	}
	// 预算已用完（含超支）：不给
	for _, left := range []float64{0, -100} {
		if got, ok := EstimateExhaustHours(left, 5, 7); ok {
			t.Errorf("预算剩 %v 已用完，不该给多久用完，得到 %v", left, got)
		}
	}
}

// 估多久用完的燃烧率窗口：不长于目标窗口的最长一档
func TestExhaustWindow(t *testing.T) {
	for days, want := range map[int]string{1: "24h", 3: "3d", 7: "3d"} { // 燃烧率最长只有 3d
		got, ok := ExhaustWindow(days)
		if !ok || got != want {
			t.Errorf("%d 天目标 → %q %v，want %q", days, got, ok, want)
		}
	}
	if got, ok := ExhaustWindow(0); ok {
		t.Errorf("没有目标窗口时不给：%q", got)
	}
}

// 允许出错次数按十进制的本意算：floor(请求数 × (100 − 目标) / 100)，不因浮点相减少一
func TestCalculateErrorBudget_AllowedEventsDecimal(t *testing.T) {
	cases := []struct {
		target      float64
		total       int64
		wantAllowed int64
	}{
		{99, 99, 0}, {99, 100, 1}, {99, 150, 1}, {99, 1000, 10}, {99, 10000, 100},
		{99.5, 199, 0}, {99.5, 200, 1}, {99.5, 1000, 5}, {99.5, 1420, 7},
		{99.9, 999, 0}, {99.9, 1000, 1}, {99.9, 1001, 1}, {99.9, 3000, 3}, {99.9, 10000, 10},
		{99.95, 1999, 0}, {99.95, 2000, 1}, {99.95, 10000, 5}, {99.95, 1_000_000, 500},
		{99.99, 9999, 0}, {99.99, 10000, 1}, {99.99, 100000, 10},
		{100, 1_000_000, 0},
		{99.9, 0, 0},
	}
	for _, c := range cases {
		b := CalculateErrorBudget(c.total, 0, c.target)
		if b.AllowedEvents != c.wantAllowed {
			t.Errorf("target %v%% requests %d: AllowedEvents = %d, want %d", c.target, c.total, b.AllowedEvents, c.wantAllowed)
		}
	}
}

// 剩余百分比按改正后的允许次数算
func TestCalculateErrorBudget_RemainingUsesDecimalAllowance(t *testing.T) {
	cases := []struct {
		total, bad int64
		target     float64
		want       float64
	}{
		{10000, 5, 99.9, 50},
		{1000, 1, 99.9, 0},
		{1000, 0, 99.9, 100},
		{1000, 2, 99.9, -100},
		{10000, 2, 99.95, 60},
	}
	for _, c := range cases {
		b := CalculateErrorBudget(c.total, c.bad, c.target)
		if !almost(b.RemainingPct, c.want) {
			t.Errorf("total %d bad %d target %v: RemainingPct = %v, want %v", c.total, c.bad, c.target, b.RemainingPct, c.want)
		}
	}
}
