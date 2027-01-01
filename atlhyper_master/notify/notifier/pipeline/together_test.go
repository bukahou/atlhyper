package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// cascade 源头 deploy 说过之后，gw 与 web 隔了一阵子也坏了、各自说过一次（说过很久才变坏的自己说）
func cascade(t *testing.T) *harness {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"deploy", "gw", "web"} {
		h.setIncidentState(id, "incident")
	}
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.advance(20 * time.Minute)
	for _, id := range []string{"gw", "web"} {
		h.link(id, "deploy", "shop/service/"+id)
		h.submit(incidentAlert(id, "prod", alert.SeverityHigh))
	}
	h.advance(groupWait)
	h.advance(groupInterval)
	h.wantSent(2)
	return h
}

func (h *harness) recovers(id string) {
	h.setIncidentState(id, "recovery")
	good := resolved(incidentAlert(id, "prod", alert.SeverityHigh))
	good.Say(alert.SummaryFacts{Code: alert.SummaryRiskCleared})
	h.submit(good)
	if id != "deploy" {
		h.link(id, "", "")
	}
}

// 归在同一个源头下的几起各自说过，好的时候攒成一条：由源头那一条说这一串都好了
func TestRecoveriesTogether_OneMessage(t *testing.T) {
	h := cascade(t)
	h.recovers("deploy")
	h.advance(2 * time.Minute)
	h.wantSent(2) // 等着另外两个
	h.recovers("gw")
	h.advance(3 * time.Minute)
	h.recovers("web")
	h.advance(groupWait)
	h.advance(groupInterval)
	messages := h.wantSent(3)
	last := messages[2]
	if !strings.Contains(last.subject, "好了 · Deployment shop/deploy") || !strings.Contains(last.subject, "一起坏的另外 2 个也好了") ||
		!strings.Contains(last.body, "服务 shop/gw") || !strings.Contains(last.body, "服务 shop/web") {
		t.Errorf("一条说完：%s\n%s", last.subject, last.body)
	}
	h.advance(time.Hour)
	h.wantSent(3)
}

// 有一个迟迟不好：等十分钟就先说，写上还剩谁；它后来好了自己说一次
func TestRecoveriesTogether_SaysWhoIsLeft(t *testing.T) {
	h := cascade(t)
	h.recovers("deploy")
	h.recovers("gw")
	h.advance(9 * time.Minute)
	h.wantSent(2)
	h.advance(2 * time.Minute)
	h.advance(groupInterval)
	messages := h.wantSent(3)
	if got := messages[2].subject; !strings.Contains(got, "它好了，服务 shop/web 还没好；一共坏了") {
		t.Errorf("要写还剩谁：%s", got)
	}
	h.recovers("web")
	h.advance(groupInterval)
	messages = h.wantSent(4)
	if got := messages[3].subject; !strings.Contains(got, "好了 · Deployment shop/web · 一共坏了") {
		t.Errorf("剩下的那个好了：%s", got)
	}
}

// 等着的时候又坏了：收件人还没听说它好过，接着算同一次，不说「又出现了」；没有别人一起的，照旧马上说
func TestRecoveriesTogether_BreaksAgainWhileWaiting(t *testing.T) {
	h := cascade(t)
	h.recovers("gw")
	h.advance(2 * time.Minute)
	h.setIncidentState("gw", "incident")
	again := incidentAlert("gw", "prod", alert.SeverityHigh)
	again.Kind = alert.KindRecurred
	h.submit(again)
	h.advance(groupInterval)
	h.wantSent(2)
	h.recovers("gw")
	h.recovers("web")
	h.recovers("deploy")
	h.advance(groupWait)
	h.advance(groupInterval)
	h.wantSent(3)

	alone := newHarness(t)
	alone.addReceiver("值班频道")
	alone.submit(incidentAlert("solo", "prod", alert.SeverityHigh))
	alone.advance(groupWait)
	alone.recovers("solo")
	alone.advance(groupInterval)
	alone.wantSent(2) // 下一轮就发
}

// 说过之后十分钟里只是变重、出的还是同一件事：不另发。副本又少了、换了问题、隔了十分钟以上、发给别的接收人的照发
func TestOnlyHeavier_NotSaidAgain(t *testing.T) {
	crash := &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"}
	pull := &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "ImagePullBackOff"}
	rate := func(now float64) *aiops.IncidentProblem {
		return &aiops.IncidentProblem{Signal: aiops.SignalAPMErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPercent, Now: now}}
	}
	says := func(code alert.SummaryCode, severity alert.Severity, p *aiops.IncidentProblem, left int) alert.Alert {
		a := incidentAlert("deploy", "prod", severity)
		a.Say(alert.SummaryFacts{Code: code, Severity: severity, Problem: p, Serving: &aiops.WorkloadReplicas{Desired: 2, Available: left}})
		return a
	}
	for _, c := range []struct {
		name          string
		before, after *aiops.IncidentProblem
		left          int
		wait          time.Duration
		want          int
	}{
		{"同一件事", crash, crash, 1, 5 * time.Minute, 1},
		{"又少了一个副本", crash, crash, 0, 5 * time.Minute, 2},
		{"换了问题", crash, pull, 1, 5 * time.Minute, 2},
		{"隔了一刻钟", crash, crash, 1, 15 * time.Minute, 2},
		{"错误率差不多", rate(20), rate(24), 1, 5 * time.Minute, 1},
		{"错误率翻了一倍多", rate(20), rate(45), 1, 5 * time.Minute, 2},
	} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.submit(says(alert.SummaryEscalated, alert.SeverityHigh, c.before, 1))
		h.advance(groupWait)
		h.advance(c.wait)
		h.submit(says(alert.SummarySeverityRaised, alert.SeverityCritical, c.after, c.left))
		h.advance(groupInterval)
		if got := len(h.sender.messages()); got != c.want {
			t.Errorf("%s：发了 %d 条，应是 %d 条", c.name, got, c.want)
		}
	}
}
