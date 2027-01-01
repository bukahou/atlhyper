package baseline

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// 定时任务建的 Job 失败：一直算到这个定时任务有一次更晚的成功；定时任务删了、暂停了的与独立的 Job 一样只算一段时间
func TestExtractJobFailures_CronJobUntilLaterSuccess(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	cron := func(change func(c *cluster.CronJob)) []cluster.CronJob {
		c := cluster.CronJob{CommonMeta: kube.CommonMeta{Namespace: "sim", Name: "load"}, LastScheduleTime: ago(10 * time.Hour), LastSuccessfulTime: ago(34 * time.Hour)}
		if change != nil {
			change(&c)
		}
		return []cluster.CronJob{c}
	}
	failed := failedJob("load-2", now.Add(-10*time.Hour), "BackoffLimitExceeded")
	succeeded := func(name string, finished *time.Time) cluster.Job {
		j := failedJob(name, now, "")
		j.Conditions, j.Failed, j.Succeeded, j.Complete, j.FinishTime = nil, 0, 1, true, finished
		return j
	}
	recent := failedJob("load-2", now.Add(-5*time.Minute), "BackoffLimitExceeded")
	for _, tc := range []struct {
		name  string
		crons []cluster.CronJob
		jobs  []cluster.Job
		want  []string // 出信号的 Job
	}{
		{"十小时前失败，之后没再成功过", cron(nil), []cluster.Job{failed}, []string{"sim/job/load-2"}},
		{"从来没成功过", cron(func(c *cluster.CronJob) { c.LastSuccessfulTime = nil }), []cluster.Job{failed}, []string{"sim/job/load-2"}},
		{"之后成功过（定时任务的状态）", cron(func(c *cluster.CronJob) { c.LastSuccessfulTime = ago(time.Hour) }), []cluster.Job{failed}, nil},
		{"之后成功过（历史里的 Job，状态还没跟上）", cron(nil), []cluster.Job{failed, succeeded("load-3", ago(time.Hour))}, nil},
		{"成功是失败之前的", cron(nil), []cluster.Job{succeeded("load-1", ago(34*time.Hour)), failed}, []string{"sim/job/load-2"}},
		{"别的定时任务成功不算", cron(nil), []cluster.Job{failed, func() cluster.Job { j := succeeded("other-3", ago(time.Hour)); j.OwnerName = "other"; return j }()}, []string{"sim/job/load-2"}},
		{"失败五分钟后就补成功了", cron(func(c *cluster.CronJob) { c.LastSuccessfulTime = ago(time.Minute) }), []cluster.Job{recent}, nil},
		{"接连失败两次：只按最近一次", cron(nil), []cluster.Job{failedJob("load-1", now.Add(-34*time.Hour), "BackoffLimitExceeded"), failed}, []string{"sim/job/load-2"}},
		{"正在跑下一次", cron(func(c *cluster.CronJob) { c.LastScheduleTime, c.ActiveJobs = ago(time.Minute), 1 }), []cluster.Job{failed}, []string{"sim/job/load-2"}},
		{"暂停了，十小时前的失败", cron(func(c *cluster.CronJob) { c.Suspend = true }), []cluster.Job{failed}, nil},
		{"暂停了，刚失败", cron(func(c *cluster.CronJob) { c.Suspend = true }), []cluster.Job{recent}, []string{"sim/job/load-2"}},
		{"定时任务删了，Job 还没清掉", nil, []cluster.Job{failed}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := &cluster.ClusterSnapshot{FetchedAt: now, CronJobs: tc.crons, Jobs: tc.jobs}
			var got []string
			for _, r := range findAllResults(ExtractDeterministicAnomaliesAt(snap, now, nil), JobFailedMetric) {
				got = append(got, r.EntityKey)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("出信号的 Job %v，要 %v", got, tc.want)
			}
		})
	}
}
