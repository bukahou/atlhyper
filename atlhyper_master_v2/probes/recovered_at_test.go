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
	if st := statusOf(def, l, now); !st.RecoveredAt.Equal(now.Add(-30 * time.Second)) {
		t.Errorf("失败之后第一次打得开的是 -30s，实际 %v", st.RecoveredAt)
	}
	l = &probe.HostLatest{Attempts: attempts(0, 200, 0)}
	at(l, 0, -30*time.Second, -60*time.Second)
	if st := statusOf(def, l, now); !st.RecoveredAt.IsZero() {
		t.Errorf("最近一次就没打开：%v", st.RecoveredAt)
	}
	if st := statusOf(def, &probe.HostLatest{Attempts: attempts(200, 302)}, now); !st.RecoveredAt.IsZero() {
		t.Errorf("最近几次都打得开：%v", st.RecoveredAt)
	}
	if st := statusOf(def, nil, now); !st.RecoveredAt.IsZero() {
		t.Errorf("没有结果：%v", st.RecoveredAt)
	}
}
