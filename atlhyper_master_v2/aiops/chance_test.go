package aiops

import "testing"

// 请求越少、失败越少，要的比例越高：全失败的三个就算，五十个里三个可能是碰巧；平时就常失败的要更多
func TestFailuresByChance(t *testing.T) {
	for _, tc := range []struct {
		requests, failures int64
		usual              float64
		chance             bool
	}{
		{3, 3, 0, false},
		{10, 3, 0, false},
		{55, 3, 0, true},
		{55, 5, 0, false},
		{55, 5, 0.03, true}, // 平时百分之三
		{55, 9, 0.03, false},
		{2000, 120, 0.03, false}, // 失败够多，看比例就行
		{2000, 60, 0.03, true},
		{100000, 90, 0.03, true},
		{0, 0, 0, false},
	} {
		if got := FailuresByChance(tc.requests, tc.failures, tc.usual); got != tc.chance {
			t.Errorf("%d 个里失败 %d 个、平时 %.0f%%：碰巧 = %v，要 %v", tc.requests, tc.failures, tc.usual*100, got, tc.chance)
		}
	}
}
