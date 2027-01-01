package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 主控停了很久才起来、或还原了一份旧备份：库里还写着「在持续」的，引擎要按新快照看过才知道还在不在。
// 看过之前不发「触发」「还在持续」；看过之后还在的照发，已经不在的不发

const longGap = 24 * time.Hour

// 停机前没送达的「触发」：起来后先等一段；这段里恢复了的不再发「触发」，只发恢复
func TestLongGap_UndeliveredFiringWaits(t *testing.T) {
	for name, stillGoing := range map[string]bool{"还在持续": true, "已经恢复": false} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			receiverID := h.addReceiver("值班频道")
			h.sender.fail(receiverID, errSendFailed)
			h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
			h.advance(groupWait)
			h.wantDeliveries("incident:api", "firing/failed")
			h.sender.fail(receiverID, nil)

			h.clock.advance(longGap)
			h.restart()
			h.advance(time.Second)
			h.wantSent(0)
			if !stillGoing {
				h.advance(5 * time.Minute)
				h.submit(resolved(incidentAlert("api", "prod", alert.SeverityHigh)))
				h.advance(groupInterval)
			}
			h.advance(settleAfterStart)
			h.advance(groupInterval)
			messages := h.wantSent(1)
			if got := strings.Contains(messages[0].body, "触发"); got != stillGoing {
				t.Errorf("发出去的是 %q", messages[0].body)
			}
			if !stillGoing {
				h.wantDeliveries("incident:api", "firing/abandoned", "resolved/success")
			}
		})
	}
}

// 停机期间到点的重复提醒：等引擎看过，还在持续才发
func TestLongGap_RepeatWaits(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)

	h.clock.advance(longGap)
	h.restart()
	h.advance(time.Second)
	h.advance(settleAfterStart - time.Minute)
	h.wantSent(1)
	h.advance(time.Minute)
	h.advance(groupWait)
	if messages := h.wantSent(2); !strings.Contains(messages[1].body, "重复提醒") {
		t.Errorf("还在持续，应当发重复提醒：%q", messages[1].body)
	}
}

// 停机时还在分组里等、没来得及发的：隔了很久同样先等
func TestLongGap_NeverSentWaits(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.clock.advance(longGap)
	h.restart()
	h.advance(time.Second)
	h.advance(groupWait)
	h.wantSent(0)
	h.advance(settleAfterStart)
	h.advance(groupWait)
	if messages := h.wantSent(1); !strings.Contains(messages[0].body, "触发") {
		t.Errorf("还在持续、从没通知过，应当发触发：%q", messages[0].body)
	}
}

// 没送达的「恢复」说的是已经过去的事，隔多久都是对的：照旧马上接着发，不漏
func TestLongGap_ResolvedStillDelivered(t *testing.T) {
	h := newHarness(t)
	receiverID := h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)
	h.sender.fail(receiverID, errSendFailed)
	h.submit(resolved(incidentAlert("api", "prod", alert.SeverityHigh)))
	h.advance(groupInterval)
	h.wantSent(1)
	h.sender.fail(receiverID, nil)
	h.clock.advance(longGap)
	h.restart()
	h.advance(time.Second)
	h.wantSent(2)
}
