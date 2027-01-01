package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

// heldUp 一处读写库、等 Station 的：进来了说一声，放行之前一直不回
type heldUp struct{ entered, release chan struct{} }

func newHeldUp() heldUp { return heldUp{make(chan struct{}), make(chan struct{})} }

func (g heldUp) wait() {
	g.entered <- struct{}{}
	<-g.release
}

type slowMiddleware struct {
	fakeMiddleware
	heldUp
}

func (m *slowMiddleware) MiddlewareTroubles() aiops.MachineTroubles {
	m.wait()
	return m.fakeMiddleware.MiddlewareTroubles()
}

type slowProbes struct {
	fakeProbes
	heldUp
}

func (p *slowProbes) ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error) {
	p.wait()
	return p.fakeProbes.ProbeStatuses(ctx, clusterID)
}

// 判一轮里读写库、等 Station 的那几步没有回来时，事件页与通知问「回到线内没有」、条件清单照样马上答，给的是上一轮的；这一轮判完再换成新的
func TestService_ReadersNotHeldUpByRound(t *testing.T) {
	cases := map[string]func(h *harness) heldUp{
		"中间件说过什么在写库": func(h *harness) heldUp {
			m := &slowMiddleware{heldUp: newHeldUp()}
			h.svc.SetMiddleware(m)
			return m.heldUp
		},
		"探测状态等 Station": func(h *harness) heldUp {
			h.svc.SetMiddleware(&fakeMiddleware{})
			p := &slowProbes{heldUp: newHeldUp()}
			h.svc.SetProbes(p)
			return p.heldUp
		},
	}
	for name, slow := range cases {
		t.Run(name, func(t *testing.T) {
			h, _, _ := machineHarness(t)
			h.snaps.snap = routedSnap()
			created, err := h.svc.Create(context.Background(), probeInput("probe.consecutive_failures", "gt", 2), "alice")
			if err != nil {
				t.Fatal(err)
			}
			h.svc.SetProbes(&fakeProbes{statuses: []model.ProbeHostStatus{up()}})
			h.svc.SetMiddleware(&fakeMiddleware{troubles: fakeTroubles{now: []aiops.MachineTrouble{badCache(severity.Medium, "memory_full")}}})
			h.advance(0)
			tr := h.sink.transitions[1]

			gate := slow(h)
			h.clock = h.clock.Add(30 * time.Second)
			judged := make(chan struct{})
			go func() { defer close(judged); h.svc.tick() }()
			<-gate.entered

			answered := make(chan bool, 1)
			go func() {
				_, _, clearing := h.svc.ClearingOf(tr.ClusterID, tr.SubjectKey, tr.IncidentID)
				h.svc.decorate(&model.AlertCondition{ID: created.ID, ClusterID: "c1"}, h.svc.newViews(context.Background()))
				answered <- clearing
			}()
			select {
			case clearing := <-answered:
				if clearing {
					t.Error("这一轮还没有判完：上一轮它还坏着")
				}
			case <-time.After(3 * time.Second):
				t.Error("判一轮没有完，问的人就一直等着")
			}
			close(gate.release)
			<-judged
			if _, _, clearing := h.svc.ClearingOf(tr.ClusterID, tr.SubjectKey, tr.IncidentID); !clearing {
				t.Error("判完了：这一轮它好了，正在等保持期")
			}
		})
	}
}
