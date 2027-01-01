package convert

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 下一次：没写时区按 UTC；写了按它；简写与 CRON_TZ 前缀都认；暂停、读不懂为 nil
func TestCronJobNextRun(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)
	cases := []struct {
		name string
		cj   cluster.CronJob
		want string
	}{
		{"每天 3 点 UTC", cluster.CronJob{Schedule: "0 3 * * *"}, "2026-12-03T03:00:00Z"},
		{"东京时区的每天 3 点", cluster.CronJob{Schedule: "0 3 * * *", TimeZone: "Asia/Tokyo"}, "2026-12-02T18:00:00Z"},
		{"每小时", cluster.CronJob{Schedule: "@hourly"}, "2026-12-02T11:00:00Z"},
		{"前缀时区", cluster.CronJob{Schedule: "CRON_TZ=Asia/Tokyo 0 3 * * *"}, "2026-12-02T18:00:00Z"},
		{"暂停", cluster.CronJob{Schedule: "0 3 * * *", Suspend: true}, ""},
		{"读不懂", cluster.CronJob{Schedule: "every day"}, ""},
		{"时区不认识", cluster.CronJob{Schedule: "0 3 * * *", TimeZone: "Mars/Base"}, ""},
	}
	for _, c := range cases {
		got := CronJobNextRun(&c.cj, now)
		if (got == nil) != (c.want == "") || (got != nil && *got != c.want) {
			t.Errorf("%s：%v，want %q", c.name, got, c.want)
		}
	}
}
