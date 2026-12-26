package alertcond

import (
	"testing"
	"time"
)

// 看探测连续失败的，从第一次没打开的那次算起；没有那个时刻、或它早于上一次恢复的，从过线算起
func TestBegan(t *testing.T) {
	t0 := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	for _, c := range []struct {
		name string
		st   condState
		want time.Time
	}{
		{"第一次没打开的那次", condState{breachSince: at(5), failingFrom: at(4)}, at(4)},
		{"不知道", condState{breachSince: at(5)}, at(5)},
		{"上一次恢复之前的不算", condState{breachSince: at(5), failingFrom: at(2), recoveredAt: at(3)}, at(5)},
	} {
		if got := c.st.began(); !got.Equal(c.want) {
			t.Errorf("%s：%v，应为 %v", c.name, got, c.want)
		}
	}
}
