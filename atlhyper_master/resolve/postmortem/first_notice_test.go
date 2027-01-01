package postmortem

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 复盘的「第一次发出通知」只算要人响应的通知（触发、升级、复发等）：触发全部没发出去、只有恢复消息发成功时算没发出过通知，
// 接手也算不出；对照：触发发成功的照常从它算
func TestTimes_FirstNoticeIgnoresResolved(t *testing.T) {
	ctx := context.Background()
	d := detail(aiops.StateStable, "critical")
	for name, c := range map[string]struct {
		list   []*database.NotifyDelivery
		notify int64
		ack    int64
	}{
		"只有恢复消息发成功": {[]*database.NotifyDelivery{{Kind: "resolved", UpdatedAt: t0.Add(30 * time.Minute)}}, -1, -1},
		"触发与恢复都发成功": {[]*database.NotifyDelivery{{Kind: "resolved", UpdatedAt: t0.Add(30 * time.Minute)}, {Kind: "firing", UpdatedAt: t0.Add(5 * time.Minute)}}, 180, 240},
		"只有升级发成功":   {[]*database.NotifyDelivery{{Kind: "escalated", UpdatedAt: t0.Add(5 * time.Minute)}}, 180, 240},
	} {
		s := &Service{deliveries: &fakeDeliveries{list: c.list}}
		tm, err := s.times(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		if secs(tm.NotifySeconds) != c.notify || secs(tm.AckSeconds) != c.ack {
			t.Errorf("%s：通知 %d 接手 %d，期望 %d %d", name, secs(tm.NotifySeconds), secs(tm.AckSeconds), c.notify, c.ack)
		}
	}
}
