package risk

import (
	"math"
	"testing"
)

// 时序权重：τ 是指数增长的时间常数（持续 τ 秒时增长到 1 − 1/e ≈ 63%，不是一半）。
// 默认 300 秒下各持续时长的权重逐项固定，改名不改行为
func TestApplyTemporalWeights_TimeConstantPinned(t *testing.T) {
	const now = int64(1_800_000_000)
	tau := DefaultRiskConfig().TemporalTimeConstant
	if tau != 300 {
		t.Fatalf("默认 τ 应为 300 秒：%v", tau)
	}
	want := map[int64]float64{
		0:    0.7,
		1:    0.700998335183643,
		208:  0.8500279203172053, // 约 τ·ln2：增长到一半
		300:  0.8896361676485672, // τ：增长到 1 − 1/e
		600:  0.9593994150290162,
		1800: 0.999256374347,
	}
	for dt, w := range want {
		got := ApplyTemporalWeights(map[string]float64{"e": 1}, map[string]int64{"e": now - dt}, now, tau)["e"]
		if math.Abs(got-w) > 1e-12 {
			t.Errorf("持续 %d 秒：权重 %v，应为 %v", dt, got, w)
		}
	}
	// 没有首次异常时刻的不加权
	if got := ApplyTemporalWeights(map[string]float64{"e": 0.5}, nil, now, tau)["e"]; got != 0.5 {
		t.Errorf("没有首次异常时刻：%v", got)
	}
}
