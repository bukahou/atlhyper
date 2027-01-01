package clockdiff

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

func TestMemory_Observe(t *testing.T) {
	m := NewMemory()
	// 每十秒一份放 d；behindAt 第几份差多少
	pass := func(from time.Time, d time.Duration, behindAt func(i int) time.Duration) time.Time {
		at := from
		for i := 0; at.Before(from.Add(d)); i++ {
			m.Observe("east", at.Add(-behindAt(i)), at)
			at = at.Add(10 * time.Second)
		}
		return at
	}
	steady := func(d time.Duration) func(int) time.Duration { return func(int) time.Duration { return d } }
	check := func(what string, off bool, behind time.Duration) {
		t.Helper()
		if d, ok := m.Current("east"); !ok || d.Off() != off || d.Behind != behind || off == d.Since.IsZero() {
			t.Errorf("%s：得 %+v，应差 %v（差过线 = %v）", what, d, behind, off)
		}
	}
	at := pass(t0, 20*time.Minute, steady(time.Second))
	check("时钟一样", false, time.Second)
	at = pass(at, 5*time.Minute, func(i int) time.Duration { return min(time.Duration(1+9*i)*time.Second, 80*time.Second) })
	check("连着几分钟送得慢", false, time.Second)
	at = pass(at, 20*time.Minute, steady(5*time.Minute))
	check("慢五分钟", true, 5*time.Minute)
	if m.ShiftOf("east") != 5*time.Minute {
		t.Errorf("看数据的时刻要加五分钟，得 %v", m.ShiftOf("east"))
	}
	at = pass(at, time.Minute, steady(time.Second))
	check("对好了时，当场就看得出", false, time.Second)
	at = pass(at, time.Minute, steady(-3*time.Minute))
	check("快三分钟", true, -3*time.Minute)
	pass(at, time.Minute, steady(time.Second))
	check("快的调回来：采集时刻往回走，当场就看得出", false, time.Second)
}

func TestShift(t *testing.T) {
	for _, tc := range []struct {
		fetched time.Time
		want    time.Duration
	}{{time.Time{}, 0}, {t0.Add(-59 * time.Second), 0}, {t0.Add(-5 * time.Minute), 5 * time.Minute}, {t0.Add(2 * time.Minute), -2 * time.Minute}} {
		if got := Shift(tc.fetched, t0); got != tc.want {
			t.Errorf("采集时刻 %v：得 %v，应是 %v", tc.fetched, got, tc.want)
		}
	}
}
