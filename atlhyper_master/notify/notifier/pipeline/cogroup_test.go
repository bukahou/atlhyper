package pipeline

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// coMember 模拟引擎发来的组员变化（同一时刻一起出问题的一组）
func (h *harness) coMember(member, group string) {
	h.t.Helper()
	h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(member), group: alert.CoGroupFingerprint(group),
		representative: group, subject: "_cluster/host/" + member + ".example.com", rule: "detector:probe_unreachable"}})
}

// probeAlert 自带检测「从外面打不开」开的事件的告警
func probeAlert(id string, severity alert.Severity) alert.Alert {
	a := incidentAlert(id, "prod", severity)
	a.Labels = map[string]string{alert.LabelNamespace: "", alert.LabelSubject: "_cluster/host/" + id + ".example.com", alert.LabelSubjectType: "host"}
	a.Title, a.Summary = id+".example.com 从外面打不开", id+".example.com 从外面连续 3 次探测失败"
	a.Details[alert.DetailProbeCheck], a.Details[alert.DetailProbeHost] = alert.ProbeCheckUnreachable, id+".example.com"
	return a
}

// 一组发一条「触发」（标题写几个入口同时打不开、列出对象），组员各自的不发（记为被组合并）；
// 部分恢复不发；全组都恢复后发一条恢复
func TestCoGroupOneFiringOneResolved(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	ids := []string{"a", "b", "c", "d", "e", "f", "g"}
	for _, id := range ids {
		h.coMember(id, "a")
		h.submit(probeAlert(id, alert.SeverityHigh))
	}
	h.advance(time.Second)
	h.advance(groupWait)

	messages := h.wantSent(1)
	if !strings.Contains(messages[0].subject, "7 个入口同时从外面打不开") || !strings.Contains(messages[0].body, "a.example.com") {
		t.Errorf("一组一条触发，写几个、列出对象：%+v", messages[0])
	}
	h.wantDeliveries(alert.CoGroupFingerprint("a"), "firing/success")
	for _, id := range ids {
		h.wantDeliveries(alert.IncidentFingerprint(id))
		if stored := h.storedAlert(alert.IncidentFingerprint(id)); stored.SuppressedBy != SuppressedByCoGroup {
			t.Errorf("组员记为被组合并：%s %+v", id, stored.SuppressedBy)
		}
	}
	if d := h.deliveries(alert.CoGroupFingerprint("a")); len(d) != 1 || d[0].IncidentID != "a" || d[0].TitleCode != alert.TitleCoGroupProbeUnreachable || d[0].TitleParams["count"] != "7" {
		t.Errorf("送达记录：调查在代表那一起、标题代码与几个：%+v", d)
	}

	// 部分恢复：不发
	h.advance(time.Minute)
	for _, id := range ids[:5] {
		h.submit(resolved(probeAlert(id, alert.SeverityHigh)))
	}
	h.advance(groupInterval)
	h.advance(groupWait)
	h.wantSent(1)

	// 全部恢复：一条恢复
	for _, id := range ids[5:] {
		h.submit(resolved(probeAlert(id, alert.SeverityHigh)))
	}
	h.advance(time.Second)
	h.advance(groupInterval)
	messages = h.wantSent(2)
	if !strings.Contains(messages[1].body, "恢复") {
		t.Errorf("全组恢复后一条恢复：%+v", messages[1])
	}
	h.wantDeliveries(alert.CoGroupFingerprint("a"), "firing/success", "resolved/success")
}

// 组员的严重度升高（高于组现在的严重度）：照发一条升级
func TestCoGroupSeverityRaisedIsSent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"a", "b", "c"} {
		h.coMember(id, "a")
		h.submit(probeAlert(id, alert.SeverityMedium))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	h.wantSent(1)

	h.advance(time.Minute)
	h.submit(probeAlert("b", alert.SeverityCritical))
	h.advance(time.Second)
	h.advance(groupInterval)
	h.wantDeliveries(alert.CoGroupFingerprint("a"), "firing/success", "escalated/success")
}

// 重启：组员的告警从库里读回时仍算被组合并（不按新告警逐条补发），组的那一条接着持续
func TestCoGroupSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"a", "b", "c"} {
		h.coMember(id, "a")
		h.submit(probeAlert(id, alert.SeverityHigh))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	h.wantSent(1)

	h.restart()
	h.advance(time.Second)
	h.advance(groupWait)
	h.advance(groupInterval)
	h.wantSent(1)
	for _, id := range []string{"a", "b", "c"} {
		h.submit(resolved(probeAlert(id, alert.SeverityHigh)))
	}
	h.advance(time.Second)
	h.advance(groupInterval)
	h.wantDeliveries(alert.CoGroupFingerprint("a"), "firing/success", "resolved/success")
	_ = fmt.Sprint
}

// coMemberClosed 模拟引擎发来的「组员的事件关闭了」
func (h *harness) coMemberClosed(member, group string) {
	h.t.Helper()
	h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(member), group: alert.CoGroupFingerprint(group), closed: true}})
}

// coMembersOf 组员表里这一组还记着几个
func (h *harness) coMembersOf(group string) int {
	n := 0
	for _, u := range h.p.coMembers {
		if u.group == alert.CoGroupFingerprint(group) {
			n++
		}
	}
	return n
}

// 组员表：组员的事件都关闭、组的那一条恢复也发出去了，这一组的条目清掉；有组员关闭但组还在持续时不清（个数不变）；
// 从来没有告警的组（组员都没升级过）全部关闭后同样清掉
func TestCoGroupMembersReleasedWhenGroupDone(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"a", "b", "c"} {
		h.coMember(id, "a")
		h.submit(probeAlert(id, alert.SeverityHigh))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	h.wantSent(1)

	h.submit(resolved(probeAlert("a", alert.SeverityHigh)))
	h.coMemberClosed("a", "a")
	h.advance(time.Second)
	if h.coMembersOf("a") != 3 {
		t.Fatalf("组还在持续：一个组员关闭了也不清（还记着 %d 个）", h.coMembersOf("a"))
	}
	if got := h.p.alerts[alert.CoGroupFingerprint("a")]; got == nil || got.alert.Details[alert.DetailCoGroupSize] != "3" {
		t.Errorf("组的个数不变：%+v", got)
	}

	for _, id := range []string{"b", "c"} {
		h.submit(resolved(probeAlert(id, alert.SeverityHigh)))
	}
	h.advance(time.Second)
	h.advance(groupInterval)
	h.wantDeliveries(alert.CoGroupFingerprint("a"), "firing/success", "resolved/success")
	if h.coMembersOf("a") != 3 {
		t.Errorf("恢复发出去了，但组员还没都关闭（还在恢复观察，可能复发）：不清")
	}
	h.coMemberClosed("b", "a")
	h.coMemberClosed("c", "a")
	h.advance(time.Second)
	if h.coMembersOf("a") != 0 {
		t.Errorf("组员都关闭、恢复已发出：这一组清掉（还记着 %d 个）", h.coMembersOf("a"))
	}

	for _, id := range []string{"x", "y", "z"} {
		h.coMember(id, "x")
	}
	for _, id := range []string{"x", "y", "z"} {
		h.coMemberClosed(id, "x")
	}
	h.advance(time.Second)
	if len(h.p.coMembers) != 0 {
		t.Errorf("从来没有告警的组，组员都关闭后清掉：%+v", h.p.coMembers)
	}
}

// 组员表到了上限：先腾出最早记下的那一组（它的组员已有告警的仍按告警上记着的组合并）
func TestCoGroupMembersLimit(t *testing.T) {
	h := newHarness(t)
	h.p.coMemberLimit = 6
	for _, id := range []string{"a", "b", "c"} {
		h.coMember(id, "a")
	}
	for _, id := range []string{"d", "e", "f"} {
		h.coMember(id, "d")
	}
	h.coMember("g", "g")
	if len(h.p.coMembers) != 4 || h.coMembersOf("a") != 0 || h.coMembersOf("d") != 3 || h.coMembersOf("g") != 1 {
		t.Errorf("到了上限腾出最早记下的那一组：%d 条，a 组 %d、d 组 %d、g 组 %d", len(h.p.coMembers), h.coMembersOf("a"), h.coMembersOf("d"), h.coMembersOf("g"))
	}
	h.coMember("d", "d") // 已记着的再来一次不算新增
	if len(h.p.coMembers) != 4 {
		t.Errorf("已记着的不占新的位置：%d", len(h.p.coMembers))
	}
}
