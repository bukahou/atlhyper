package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

type fakePlans struct {
	status map[string]string
	err    error
}

func (f *fakePlans) Get(_ context.Context, id string) (*database.ActionPlan, error) {
	if f.err != nil {
		return nil, f.err
	}
	status, ok := f.status[id]
	if !ok {
		return nil, nil
	}
	return &database.ActionPlan{ID: id, Status: status}, nil
}

// waiting 一次调查给出的几份方案（编号）在等人批准：登记成待批准，并造出那一条说明
func (h *harness) waiting(incidentID string, planIDs ...string) alert.Notice {
	h.t.Helper()
	n := alert.Notice{Kind: aiops.ActivityPlanWaiting, IncidentID: incidentID, CreatedAt: h.clock.now()}
	for _, id := range planIDs {
		h.plans.status[id] = model.PlanProposed
		change, err := json.Marshal(model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: id}})
		if err != nil {
			h.t.Fatal(err)
		}
		n.Waiting = append(n.Waiting, aiops.WaitingPlan{ID: id, IncidentID: incidentID, ForIncident: incidentID, Target: "shop/deployment/" + id, Kind: model.ChangeRestart, Change: string(change), Superseded: true})
	}
	return n
}

// waitingMessages 发出去的「有方案等你批准」的第一行
func (h *harness) waitingMessages() []string {
	h.t.Helper()
	var out []string
	for _, m := range h.sender.messages() {
		if strings.Contains(m.subject, "方案等你批准") {
			out = append(out, m.subject)
		}
	}
	return out
}

func (h *harness) wantWaiting(want ...string) {
	h.t.Helper()
	if got := h.waitingMessages(); !slices.Equal(got, want) {
		h.t.Fatalf("说「有方案等你批准」：\n%s\n期望：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (h *harness) openIncident(id string) {
	h.t.Helper()
	h.submit(incidentAlert(id, "prod", alert.SeverityHigh))
	h.advance(groupWait)
}

// 走分组等待；说一次，之后不再提醒，重启也不重复说
func TestPlanWaiting_SaidOnceThroughGrouping(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openIncident("api")
	h.notice(h.waiting("api", "p1"))
	h.advance(groupWait - time.Second)
	h.wantWaiting() // 还在分组等待里
	h.advance(time.Second)
	one := "[prod] 有一个方案等你批准：滚动重启 Deployment shop/p1（原因：Deployment shop/api 风险异常）"
	h.wantWaiting(one)
	h.wantNoticeDeliveries("plan_waiting/success")

	h.restart()
	h.advance(settleAfterStart)
	h.advance(24 * time.Hour)
	h.wantWaiting(one)
}

// 等分组的时候主控重启：起来之后接着说，只说一次
func TestPlanWaiting_SurvivesRestart(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openIncident("api")
	h.notice(h.waiting("api", "p1"))
	h.restart()
	h.advance(time.Second)
	h.advance(groupWait)
	if got := h.waitingMessages(); len(got) != 1 {
		t.Fatalf("重启前没来得及说的接着说：%v", got)
	}
	h.restart()
	h.advance(time.Second)
	h.advance(groupWait)
	if got := h.waitingMessages(); len(got) != 1 {
		t.Fatalf("说过的不重复：%v", got)
	}
}

// 几份合成一条：一次调查给的几份、同一段时间里别的调查给的
func TestPlanWaiting_Merged(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openIncident("api")
	h.openIncident("web")
	h.notice(h.waiting("api", "p1", "p2"))
	h.advance(10 * time.Second)
	h.notice(h.waiting("web", "p3"))
	h.advance(groupWait)
	h.wantWaiting("[prod] 有 3 个方案等你批准：滚动重启 Deployment shop/p1（原因：Deployment shop/api 风险异常）；另有 2 个")
	body := h.sender.messages()[len(h.sender.messages())-1].body
	for _, want := range []string{"滚动重启 Deployment shop/p2（原因：Deployment shop/api 风险异常）", "滚动重启 Deployment shop/p3（原因：Deployment shop/web 风险异常）"} {
		if !strings.Contains(body, want) {
			t.Errorf("正文要逐份写上「%s」：\n%s", want, body)
		}
	}
	h.wantNoticeDeliveries("plan_waiting/success")

	// 紧接着又有一份：满分组间隔再说
	h.notice(h.waiting("web", "p4"))
	h.advance(groupWait)
	if got := h.waitingMessages(); len(got) != 1 {
		t.Fatalf("分组间隔没满：%v", got)
	}
	h.advance(groupInterval)
	if got := h.waitingMessages(); len(got) != 2 {
		t.Fatalf("分组间隔满了要说：%v", got)
	}
}

// 说它不推迟告警：同一个集群后面来的告警照自己的分组等待发
func TestPlanWaiting_DoesNotDelayAlerts(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openIncident("api")
	h.advance(groupInterval)
	h.notice(h.waiting("api", "p1"))
	h.advance(groupWait)
	h.submit(incidentAlert("web", "prod", alert.SeverityCritical))
	h.advance(groupWait)
	h.wantDeliveries("incident:web", "firing/success")
}

// 不在等了的不补说：批准了、撤回了、过期了（被新的一份替掉也是过期）、读不到了；还在等的照说
func TestPlanWaiting_NoLongerWaiting(t *testing.T) {
	for _, status := range []string{model.PlanExecuting, model.PlanKept, model.PlanExpired, ""} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.openIncident("api")
		h.notice(h.waiting("api", "p1", "p2"))
		if h.plans.status["p1"] = status; status == "" {
			delete(h.plans.status, "p1")
		}
		h.advance(groupWait)
		h.wantWaiting("[prod] 有一个方案等你批准：滚动重启 Deployment shop/p2（原因：Deployment shop/api 风险异常）")
	}
}

// 事件已经好了的不说
func TestPlanWaiting_IncidentRecovered(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openIncident("api")
	h.notice(h.waiting("api", "p1"))
	h.submit(resolved(incidentAlert("api", "prod", alert.SeverityHigh)))
	h.advance(groupWait)
	h.advance(24 * time.Hour)
	h.wantWaiting()
	h.wantNoticeDeliveries()
}

// 被静默的先留着：静默结束时还在等的说，已经不在等的不说；期间主控重启也一样
func TestPlanWaiting_Silenced(t *testing.T) {
	for name, approved := range map[string]bool{"还在等": false, "期间批准了": true} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			h.addSilence(&database.NotifySilence{Namespace: "shop", StartsAt: h.clock.now().Add(-time.Minute), EndsAt: h.clock.now().Add(time.Hour)})
			h.openIncident("api")
			h.notice(h.waiting("api", "p1"))
			h.advance(groupWait)
			h.wantWaiting()
			h.restart()
			h.advance(groupWait)
			h.wantWaiting()
			want := 1
			if approved {
				h.plans.status["p1"], want = model.PlanWatching, 0
			}
			h.advance(time.Hour)
			h.advance(groupWait)
			if got := h.waitingMessages(); len(got) != want {
				t.Errorf("静默结束后应说 %d 次：%v", want, got)
			}
		})
	}
}

// 关掉开关、不到严重度门槛、没有告警的事件（如只到过警告、计划内的）：不说
func TestPlanWaiting_NotSaid(t *testing.T) {
	for name, set := range map[string]func(*harness){
		"开关关着":   func(h *harness) { h.planWaitingOff = true },
		"不到门槛":   func(h *harness) { h.setPolicy(func(p *database.NotifyPolicy) { p.MinSeverity = "critical" }) },
		"事件通知关着": func(h *harness) { h.setPolicy(func(p *database.NotifyPolicy) { p.IncidentAlertsEnabled = false }) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			set(h)
			h.openIncident("api")
			h.notice(h.waiting("api", "p1"))
			h.advance(groupWait)
			h.wantWaiting()
			h.wantNoticeDeliveries()
		})
	}
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.notice(h.waiting("nobody-knows", "p1"))
	h.advance(groupWait)
	h.wantWaiting()
}

// 组员的告警不单独发、通知的是整组那一条：它的方案在等批准照样说（这一条自己写清了要改什么、为了哪件事）
func TestPlanWaiting_MemberOfGroup(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.nodeMember("node", "shop/deployment/node")
	h.nodeMember("api", "shop/deployment/api")
	h.submit(incidentAlert("node", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.advance(groupWait)
	h.notice(h.waiting("api", "p1"))
	h.advance(groupWait)
	h.wantWaiting("[prod] 有一个方案等你批准：滚动重启 Deployment shop/p1（原因：Deployment shop/api 风险异常）")
}

// 发失败了重试之前再看一次：这时已经批准了的不再发，送达记录写原因；还在等的照发
func TestPlanWaiting_RetryRechecks(t *testing.T) {
	for name, approved := range map[string]bool{"还在等": false, "批准了": true} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			id := h.addReceiver("值班频道")
			h.openIncident("api")
			h.notice(h.waiting("api", "p1"))
			h.sender.fail(id, errors.New("超时"))
			h.advance(groupWait)
			h.sender.fail(id, nil)
			want, reason := "plan_waiting/success", ""
			if approved {
				h.plans.status["p1"] = model.PlanWatching
				want, reason = "plan_waiting/abandoned", errorPlanSettled
			}
			h.advance(retryBackoff[0])
			h.wantNoticeDeliveries(want)
			if d := h.noticeDeliveries()[0]; approved && d.ErrorKind != reason {
				t.Errorf("停下的原因：%q", d.ErrorKind)
			}
		})
	}
}

// 方案的状态读不出来：照说，不当成已经不在等
func TestPlanWaiting_StatusUnreadable(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openIncident("api")
	h.notice(h.waiting("api", "p1"))
	h.plans.err = errors.New("database is locked")
	h.advance(groupWait)
	if got := h.waitingMessages(); len(got) != 1 {
		t.Errorf("照说：%v", got)
	}
}
