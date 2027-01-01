package pipeline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 一个服务比平时差、一直没回来：头一天照原来的重复间隔（4 小时）提醒，满一天之后一天一次；别的事件一直照原来的间隔
func TestWorseThanUsual_RemindsOnceADayAfterADay(t *testing.T) {
	for _, tc := range []struct {
		name  string
		worse bool
		days  [3]int // 第一、二、三天各几条
	}{
		{"持续变差", true, [3]int{6, 1, 1}},
		{"别的事件", false, [3]int{6, 6, 6}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			a := incidentAlert("slow", "shop", alert.SeverityHigh)
			if tc.worse {
				a.Details[alert.DetailWorseSince] = h.clock.now().UTC().Format(time.RFC3339)
			}
			h.submit(a)
			h.advance(groupWait)
			sent := 0
			for day, want := range tc.days {
				for passed := time.Duration(0); passed < 24*time.Hour; passed += 10 * time.Minute {
					h.advance(10 * time.Minute)
				}
				if got := len(h.sender.messages()) - sent; got != want {
					t.Errorf("第 %d 天 %d 条，应为 %d", day+1, got, want)
				}
				sent = len(h.sender.messages())
			}
		})
	}
}
