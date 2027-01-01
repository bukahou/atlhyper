package pipeline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// withProblem 事件告警带上是哪种问题、开在哪种对象上
func withProblem(a alert.Alert, signal, subjectType string) alert.Alert {
	a.Details[alert.DetailProblemSignal], a.Labels[alert.LabelSubjectType] = signal, subjectType
	return a
}

// 定时任务失败一天再提醒一次（急不过下一次运行）；别的事件照旧按重复间隔，单独跑的 Job、定时任务上的别的问题也照旧
func TestCronFailure_RemindsOnceADay(t *testing.T) {
	for _, tc := range []struct {
		name, signal, subjectType string
		sentInADay                int
	}{
		{"定时任务失败", aiops.SignalJobFailed, "cronjob", 1},
		{"单独跑的 Job 失败", aiops.SignalJobFailed, "job", 6},
		{"定时任务上的别的问题", aiops.SignalNotReady, "cronjob", 6},
		{"别的事件", aiops.SignalNotReady, "deployment", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			h.submit(withProblem(incidentAlert("backup", "ops", alert.SeverityHigh), tc.signal, tc.subjectType))
			h.advance(groupWait)
			h.wantSent(1)
			for passed := time.Duration(0); passed < 24*time.Hour-10*time.Minute; passed += 10 * time.Minute {
				h.advance(10 * time.Minute)
			}
			h.wantSent(tc.sentInADay)
			if tc.sentInADay == 1 { // 满一天：再提醒一次
				h.advance(10 * time.Minute)
				h.advance(groupWait)
				h.wantSent(2)
			}
		})
	}
}
