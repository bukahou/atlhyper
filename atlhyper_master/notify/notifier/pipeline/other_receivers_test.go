package pipeline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
)

// 通知规则把不同的告警分给不同的接收人（按严重度、来源）时，别人替它说的那一条要发得到它自己该发到的人才算说过

// twoTeams 严重的（或只有集群失联）发给值班，其余的发给频道；both 为真时前一条规则也发给频道
func (h *harness) twoTeams(first database.NotifyRule, both bool) (oncall, channel int64) {
	h.t.Helper()
	oncall, channel = h.addReceiver("值班"), h.addReceiver("频道")
	first.Name, first.Enabled, first.ReceiverIDs = "先看的", true, []int64{oncall}
	if both {
		first.ReceiverIDs = append(first.ReceiverIDs, channel)
	}
	h.addRule(&first)
	h.addRule(&database.NotifyRule{Name: "其余的", Enabled: true, Position: 1, ReceiverIDs: []int64{channel}})
	return oncall, channel
}

func (h *harness) sentTo(receiverID int64) (n int) {
	for _, m := range h.sender.messages() {
		if m.receiverID == receiverID {
			n++
		}
	}
	return n
}

func TestToldByRoot_OtherReceivers(t *testing.T) {
	critical := database.NotifyRule{MinSeverity: string(alert.SeverityCritical)}
	for _, tc := range []struct {
		name            string
		both, one       bool // 严重的也发给频道 / 只有一套规则
		root, member    alert.Severity
		oncall, channel int // 各收到几条
		itself          bool
	}{
		{name: "源头只发给频道，受影响的严重", root: alert.SeverityHigh, member: alert.SeverityCritical, oncall: 1, channel: 1, itself: true},
		{name: "源头严重、只发给值班，受影响的发给频道", root: alert.SeverityCritical, member: alert.SeverityHigh, oncall: 1, channel: 1, itself: true},
		{name: "源头严重、两边都发", both: true, root: alert.SeverityCritical, member: alert.SeverityHigh, oncall: 1, channel: 1},
		{name: "只有一套规则", one: true, root: alert.SeverityHigh, member: alert.SeverityCritical, channel: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			var oncall, channel int64
			if tc.one {
				channel = h.addReceiver("频道")
			} else {
				oncall, channel = h.twoTeams(critical, tc.both)
			}
			h.setIncidentState("db", "incident")
			h.setIncidentState("cart", "incident")
			h.submit(incidentAlert("db", "prod", tc.root))
			h.link("cart", "db", "shop/deployment/cart")
			h.submit(incidentAlert("cart", "prod", tc.member))
			h.advance(groupWait)
			h.advance(10 * time.Minute)
			if a, b := h.sentTo(oncall), h.sentTo(channel); a != tc.oncall || b != tc.channel {
				t.Errorf("值班 %d 条、频道 %d 条，应为 %d、%d", a, b, tc.oncall, tc.channel)
			}
			if itself := len(h.deliveryKinds("incident:cart")) > 0; itself != tc.itself {
				t.Errorf("受影响的那一起自己说了没有：%v，应为 %v", itself, tc.itself)
			}
		})
	}
}

// 组替组员说、集群失联压掉别的：同样只对收得到的人算数
func TestToldByGroupOrCluster_OtherReceivers(t *testing.T) {
	for _, split := range []bool{true, false} {
		want := map[bool]int{true: 1, false: 0}[split]
		h := newHarness(t)
		if split {
			h.twoTeams(database.NotifyRule{MinSeverity: string(alert.SeverityCritical)}, false)
		} else {
			h.addReceiver("频道")
		}
		for id, severity := range map[string]alert.Severity{"a": alert.SeverityCritical, "b": alert.SeverityCritical, "c": alert.SeverityHigh} {
			h.setIncidentState(id, "incident")
			h.coMember(id, "a")
			h.submit(probeAlert(id, severity))
		}
		h.advance(time.Second)
		h.advance(groupWait)
		h.advance(10 * time.Minute)
		if b, c := len(h.deliveryKinds("incident:b")), len(h.deliveryKinds("incident:c")); b != 0 || c != want {
			t.Errorf("组，分接收人 %v：由组说得到的那个自己发了 %d 条（应为 0），说不到的 %d 条（应为 %d）", split, b, c, want)
		}

		h = newHarness(t)
		if split {
			h.twoTeams(database.NotifyRule{Sources: []string{string(alert.SourceHeartbeat)}}, false)
		} else {
			h.addReceiver("频道")
		}
		h.submit(heartbeatAlert("prod"))
		h.advance(groupWait)
		h.setIncidentState("cart", "incident")
		h.submit(incidentAlert("cart", "prod", alert.SeverityHigh))
		h.advance(groupWait)
		if got := len(h.deliveryKinds("incident:cart")); got != want {
			t.Errorf("集群失联，分接收人 %v：发了 %d 条，应为 %d", split, got, want)
		}
	}
}
