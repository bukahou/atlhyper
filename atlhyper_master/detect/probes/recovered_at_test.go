package probes

import (
	"testing"
	"time"

	"AtlHyper/model_v3/probe"
)

// 入口一类事件的服务恢复：最近一次没打开之后第一次打得开的那次（新 → 旧）；最近一次就没打开、都打得开、没有结果时为零
func TestStatusOf_RecoveredAt(t *testing.T) {
	def := probe.DefaultTarget("shop.example.com")
	at := func(l *probe.HostLatest, d ...time.Duration) {
		for i := range l.Attempts {
			l.Attempts[i].At = now.Add(d[i]).Format(time.RFC3339)
		}
	}
	l := &probe.HostLatest{Attempts: attempts(200, 200, 0, 503, 200)}
	at(l, 0, -30*time.Second, -60*time.Second, -90*time.Second, -120*time.Second)
	if st := statusOf(opened(def), l, now); !st.RecoveredAt.Equal(now.Add(-30 * time.Second)) {
		t.Errorf("失败之后第一次打得开的是 -30s，实际 %v", st.RecoveredAt)
	}
	l = &probe.HostLatest{Attempts: attempts(0, 200, 0)}
	at(l, 0, -30*time.Second, -60*time.Second)
	if st := statusOf(opened(def), l, now); !st.RecoveredAt.IsZero() {
		t.Errorf("最近一次就没打开：%v", st.RecoveredAt)
	}
	if st := statusOf(opened(def), &probe.HostLatest{Attempts: attempts(200, 302)}, now); !st.RecoveredAt.IsZero() {
		t.Errorf("最近几次都打得开：%v", st.RecoveredAt)
	}
	if st := statusOf(opened(def), nil, now); !st.RecoveredAt.IsZero() {
		t.Errorf("没有结果：%v", st.RecoveredAt)
	}
}

// 现在这一段连续没打开从哪次开始：前面要还看得到一次打得开；全都没打开（更早的滚出去了）、最近一次打得开、时刻读不出时不知道
func TestFailingSince(t *testing.T) {
	ok := func(at string) probe.Attempt { return probe.Attempt{At: at, StatusCode: 200} }
	bad := func(at string) probe.Attempt { return probe.Attempt{At: at, ErrorType: "timeout"} }
	const a, b, c = "2026-01-05T03:03:00Z", "2026-01-05T03:02:00Z", "2026-01-05T03:01:00Z"
	for _, x := range []struct {
		name     string
		attempts []probe.Attempt
		want     string
	}{
		{"连着两次没打开", []probe.Attempt{bad(a), bad(b), ok(c)}, b},
		{"最近一次打得开", []probe.Attempt{ok(a), bad(b), ok(c)}, ""},
		{"最近几次全没打开", []probe.Attempt{bad(a), bad(b)}, ""},
		{"时刻读不出", []probe.Attempt{bad("刚才"), ok(b)}, ""},
		{"没有结果", nil, ""},
	} {
		got := ""
		if at := failingSince(x.attempts, opened(probe.Target{})); !at.IsZero() {
			got = at.UTC().Format(time.RFC3339)
		}
		if got != x.want {
			t.Errorf("%s：%q，要 %q", x.name, got, x.want)
		}
	}
	if !failingSince(nil, opened(probe.Target{})).IsZero() {
		t.Error("没有这个域名的结果：不知道")
	}
}
