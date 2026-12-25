package alert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
)

// cronFailureRepeat 定时任务失败，两次提醒之间至少隔这么久：它急不过下一次运行，一天说一次够用
const cronFailureRepeat = 24 * time.Hour

// RepeatInterval 通知过之后多久再提醒一次：按策略或规则里的间隔 configured；定时任务失败至少隔一天
func (a *Alert) RepeatInterval(configured time.Duration) time.Duration {
	if configured > 0 && a.Details[DetailProblemSignal] == aiops.SignalJobFailed && a.Labels[LabelSubjectType] == subject.TypeCronJob {
		return max(configured, cronFailureRepeat)
	}
	return configured
}
