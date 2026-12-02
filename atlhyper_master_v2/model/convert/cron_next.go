package convert

import (
	"time"

	"github.com/robfig/cron/v3"

	"AtlHyper/model_v3/cluster"
)

// CronJobNextRun 定时任务下一次在什么时候跑（RFC 3339，UTC）。
// 解析与 K8s 的 CronJob 控制器同一个库、同一种写法（五段 + @hourly 一类简写，可带 CRON_TZ= / TZ= 前缀）；
// spec.timeZone 写了按它算，没写按 UTC（集群控制器的默认时区）。
// 暂停了、表达式或时区读不懂时为 nil：说不出就不编
func CronJobNextRun(src *cluster.CronJob, now time.Time) *string {
	if src.Suspend {
		return nil
	}
	sched, err := cron.ParseStandard(src.Schedule)
	if err != nil {
		return nil
	}
	loc := time.UTC
	if src.TimeZone != "" {
		if loc, err = time.LoadLocation(src.TimeZone); err != nil {
			return nil
		}
	}
	next := sched.Next(now.In(loc))
	if next.IsZero() {
		return nil
	}
	s := next.UTC().Format(time.RFC3339)
	return &s
}
