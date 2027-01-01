package pipeline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 送达记录里每一条「反复出现」带上是这一轮反复的第几次（独立的字段，与发出去的消息同一个数）；其余种类为 0
func TestReoccurringDeliveryRecordsCount(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	a := incidentAlert("api", "prod", alert.SeverityHigh)
	h.submit(a)
	h.advance(groupWait)
	h.advance(5 * time.Minute)
	h.submit(resolved(a))
	h.advance(groupInterval)
	h.advance(5 * time.Minute)
	h.submit(a) // 第 1 次复发：照旧发「触发」
	h.advance(groupInterval)
	h.flapOnce(a, 2*time.Minute) // 第 2 次复发（第 3 次坏）：反复出现
	h.advance(30 * time.Minute)
	h.flapOnce(a, 2*time.Minute) // 满间隔：再发一条
	h.wantDeliveries("incident:api", "firing/success", "resolved/success", "firing/success", "reoccurring/success", "reoccurring/success")

	want := []int{0, 0, 0, 3, 4}
	for i, row := range h.deliveries("incident:api") {
		if row.Reoccurrences != want[i] {
			t.Errorf("第 %d 条（%s）的次数 %d，want %d", i+1, row.Kind, row.Reoccurrences, want[i])
		}
	}
}
