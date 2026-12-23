package query

import "testing"

func TestTimeSharePct(t *testing.T) {
	for _, c := range []struct {
		child, own, want float64
	}{
		{380, 1000, 38},
		{1234, 10000, 12.3},
		{1500, 1000, 100}, // 并发调用时下游时长之和可能超过自己：封顶 100
		{10, 0, 0},        // 调用方没有服务端时长
	} {
		if got := timeSharePct(c.child, c.own); got != c.want {
			t.Errorf("timeSharePct(%v, %v) = %v", c.child, c.own, got)
		}
	}
}
