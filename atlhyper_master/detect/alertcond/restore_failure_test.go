package alertcond

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// firingThenRestart 条件开了一起事件（事件中）、一直过线；之后换一个新的服务实例按启动的流程接（读没关闭的事件先失败 openFails 次）
func firingThenRestart(t *testing.T, openFails int) *harness {
	t.Helper()
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(0), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("过线就开事件并升级：%v", k)
	}
	own := h.sink.transitions[0].IncidentID
	h.sink.open = []*aiops.Incident{{ID: own, ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout",
		Source: database.IncidentSourceCondition, ConditionID: c.ID, StartedAt: h.clock}}
	h.sink.openFails = openFails

	h.clock = h.clock.Add(30 * time.Second)
	h.svc = NewConditionService(h.db.AlertConditions, h.sink, h.snaps)
	h.svc.now = func() time.Time { return h.clock }
	h.svc.retrySleep = func(context.Context, time.Duration) error { return nil }
	return h
}

// 启动时读没关闭的事件失败一次、之后读得到：同一个持续过线的条件接着管原来那一起，不另开、不多发开立；
// 对照：一次都没失败时同样不另开
func TestService_StartRestoreReadFailsOnce(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fails int
	}{
		{"对照：读成功", 0},
		{"失败一次", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := firingThenRestart(t, tc.fails)
			if err := h.svc.Start(); err != nil {
				t.Fatalf("重试后读到了，启动应成功: %v", err)
			}
			t.Cleanup(h.svc.Stop)
			h.advance(30 * time.Second)
			h.advance(30 * time.Second)
			if k := h.sink.kinds(); len(k) != 2 {
				t.Fatalf("接着管原来那一起，不另开：%v", k)
			}
		})
	}
}

// 一直读不到没关闭的事件：启动失败，不带着空的进度往下判（不会因此另开一起）
func TestService_StartRestoreKeepsFailing(t *testing.T) {
	h := firingThenRestart(t, -1)
	err := h.svc.Start()
	t.Cleanup(h.svc.Stop)
	if err == nil {
		h.advance(30 * time.Second)
		t.Fatalf("一直读不到没关闭的事件时启动应失败；实际启动成功，之后：%v", h.sink.kinds())
	}
	if !errors.Is(err, errOpenReadFailed) || len(h.svc.states) != 0 {
		t.Errorf("启动失败带上读库的错误、不留进度：%v %+v", err, h.svc.states)
	}
}
