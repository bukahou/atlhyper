package alert

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/subject"
)

// onceADay 一天说一次够用的三种：定时任务失败（急不过下一次运行），内存快到上限（第一条里写了大约什么时候到），一个服务比平时差、一整天都没回来
const onceADay = 24 * time.Hour

// RepeatInterval 通知过之后多久再提醒一次：按策略或规则里的间隔 configured。三种至少隔一天：定时任务失败；内存快到上限；
// 一个服务比平时差、满 aiops.NewUsualAfter 还没回来的（从这时起人可以在事件页把它认作新的平时）
func (a *Alert) RepeatInterval(configured time.Duration, now time.Time) time.Duration {
	if configured <= 0 {
		return configured
	}
	cronFailure := a.Details[DetailProblemSignal] == aiops.SignalJobFailed && a.Labels[LabelSubjectType] == subject.TypeCronJob
	if cronFailure || a.Details[DetailProblemSignal] == aiops.SignalMemoryFilling || a.worseSince(now.Add(-aiops.NewUsualAfter)) {
		return max(configured, onceADay)
	}
	return configured
}

// worseSince 说的是一个服务比平时差（「持续变差」），并且 at 之前就开始了
func (a *Alert) worseSince(at time.Time) bool {
	return a.Details[DetailWorseSince] != "" && !stampOf(a.Details[DetailWorseSince]).After(at)
}

func stampOf(text string) time.Time {
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Now() // 读不出来的当刚开始：照原来的间隔提醒
	}
	return at
}
