package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
)

// flapOnce 恢复（跑够分组间隔，没压着的恢复通知发出去）、再过 down 又触发（再跑够分组间隔）
func (h *harness) flapOnce(a alert.Alert, down time.Duration) {
	h.t.Helper()
	h.submit(resolved(a))
	h.advance(groupInterval)
	h.advance(down)
	h.submit(a)
	h.advance(groupInterval)
}

// 同一个告警恢复通知发出后不久又触发：第 1 次恢复、第 1 次复发照旧各发一条；之后恢复要稳定够久才发，
// 等待期间又触发的不另发「触发」，改成「反复出现，已第 N 次」，至多每 30 分钟一条；稳定之后发一条恢复
func TestReoccurringIsMerged(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	a := incidentAlert("api", "prod", alert.SeverityHigh)
	h.submit(a)
	h.advance(groupWait)
	h.advance(5 * time.Minute)
	h.submit(resolved(a))
	h.advance(groupInterval)
	h.wantSent(2) // 触发、恢复

	h.advance(5 * time.Minute)
	h.submit(a) // 第 1 次复发：照旧
	h.advance(groupInterval)
	h.wantSent(3)

	h.flapOnce(a, 2*time.Minute) // 恢复压着；第 2 次复发：反复出现
	messages := h.wantSent(4)
	if !strings.Contains(messages[3].body, "里第 3 次了，每次大约 5 分钟：") {
		t.Errorf("第 2 次复发（第 3 次坏）应发「…里第 3 次了，每次大约…」：%s", messages[3].body)
	}
	h.flapOnce(a, 2*time.Minute) // 第 3 次：距上一条反复不到 30 分钟，不发
	h.flapOnce(a, 2*time.Minute)
	h.wantSent(4)
	if row := h.storedAlert("incident:api"); row.Reoccurrences != 4 || row.Status != "firing" {
		t.Errorf("落库的次数与状态：%+v", row)
	}

	h.advance(30 * time.Minute)
	h.flapOnce(a, 2*time.Minute) // 距上一条反复满 30 分钟：再发一条，第 5 次
	messages = h.wantSent(5)
	if !strings.Contains(messages[4].body, "1 小时 33 分钟里第 6 次了，每次大约") {
		t.Errorf("满间隔后再发：%s", messages[4].body)
	}

	h.submit(resolved(a))
	h.advance(29 * time.Minute)
	h.wantSent(5)
	h.advance(2 * time.Minute) // 稳定满 30 分钟：发恢复
	h.advance(groupWait)
	messages = h.wantSent(6)
	if !strings.Contains(messages[5].body, "恢复") {
		t.Errorf("稳定之后发恢复：%s", messages[5].body)
	}
	h.wantDeliveries("incident:api", "firing/success", "resolved/success", "firing/success", "reoccurring/success", "reoccurring/success", "resolved/success")
}

// 反复期间严重度升高：真的变化，照发，不被间隔挡住
func TestReoccurringSeverityRaisedIsSent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	a := incidentAlert("api", "prod", alert.SeverityHigh)
	h.submit(a)
	h.advance(groupWait)
	h.flapOnce(a, 2*time.Minute) // 恢复、第 1 次复发
	h.flapOnce(a, 2*time.Minute) // 第 2 次：反复出现
	h.wantSent(4)
	h.submit(resolved(a))
	h.advance(2 * time.Minute)
	h.submit(incidentAlert("api", "prod", alert.SeverityCritical))
	h.advance(groupInterval)
	messages := h.wantSent(5)
	if !strings.Contains(messages[4].body, "升级") {
		t.Errorf("严重度升高照发：%s", messages[4].body)
	}
}

// 恢复通知发出 60 分钟以后才再触发：不算反复，从头算
func TestLateRecurrenceStartsOver(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	a := incidentAlert("api", "prod", alert.SeverityHigh)
	h.submit(a)
	h.advance(groupWait)
	h.flapOnce(a, 2*time.Minute) // 第 1 次复发
	h.submit(resolved(a))
	h.advance(31 * time.Minute) // 压着的恢复稳定后发出
	h.advance(groupWait)
	h.wantSent(4)
	h.advance(61 * time.Minute)
	h.submit(a)
	h.advance(groupInterval)
	messages := h.wantSent(5)
	if !strings.Contains(messages[4].body, "触发") || strings.Contains(messages[4].body, "反复出现") {
		t.Errorf("隔得久的按触发发：%s", messages[4].body)
	}
	if row := h.storedAlert("incident:api"); row.Reoccurrences != 0 {
		t.Errorf("次数从头算：%+v", row)
	}
}

// 重启：压着的恢复、次数、上一条反复的时刻都接得上
func TestReoccurringSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	a := incidentAlert("api", "prod", alert.SeverityHigh)
	h.submit(a)
	h.advance(groupWait)
	h.flapOnce(a, 2*time.Minute) // 第 1 次复发
	h.flapOnce(a, 2*time.Minute) // 第 2 次：反复出现
	h.wantSent(4)
	h.submit(resolved(a))
	h.advance(time.Minute)
	h.restart()
	h.submit(a) // 压着恢复时又触发：第 3 次，距上一条反复不到 30 分钟，不发
	h.advance(groupInterval)
	h.wantSent(4)
	h.submit(resolved(a))
	h.advance(time.Minute)
	h.restart()
	h.advance(31 * time.Minute) // 重启后压着的恢复照样到点发出
	h.advance(groupWait)
	messages := h.wantSent(5)
	if !strings.Contains(messages[4].body, "恢复") {
		t.Errorf("重启后照样发恢复：%s", messages[4].body)
	}
}

// 策略把「短时间」设成 0：不合并（与原来一样成对地发）
func TestReoccurDisabledByPolicy(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setPolicy(func(p *database.NotifyPolicy) { p.ReoccurWindowSeconds = 0 })
	a := incidentAlert("api", "prod", alert.SeverityHigh)
	h.submit(a)
	h.advance(groupWait)
	for i := 0; i < 3; i++ {
		h.flapOnce(a, 2*time.Minute)
	}
	h.wantDeliveries("incident:api", "firing/success", "resolved/success", "firing/success", "resolved/success", "firing/success", "resolved/success", "firing/success")
}
