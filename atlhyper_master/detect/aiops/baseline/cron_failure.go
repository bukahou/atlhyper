package baseline

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 定时任务的失败要等它下一次成功才算过去：每晚的备份失败了，没人补跑的话，到第二晚之前就是没有备份。
// 成没成功过看 K8s 写在定时任务上的上次成功时刻与历史里的 Job，主控不另记：重启之后照样判得出

// cronFailures 各定时任务最近一次失败与最近一次成功（键「命名空间/定时任务名」）
type cronFailures struct {
	active map[string]bool // 还在、没暂停的定时任务
	// failed / succeeded 历史里最近一次失败的 Job 与判定的时刻、最近一次成功的时刻
	failed    map[string]*cluster.Job
	failedAt  map[string]time.Time
	succeeded map[string]time.Time
}

func cronFailuresOf(snap *cluster.ClusterSnapshot) cronFailures {
	f := cronFailures{active: map[string]bool{}, failed: map[string]*cluster.Job{}, failedAt: map[string]time.Time{}, succeeded: map[string]time.Time{}}
	succeeded := func(key string, at *time.Time) {
		if at != nil && at.After(f.succeeded[key]) {
			f.succeeded[key] = *at
		}
	}
	for i := range snap.CronJobs {
		c := &snap.CronJobs[i]
		key := c.Namespace + "/" + c.Name
		f.active[key] = !c.Suspend
		succeeded(key, c.LastSuccessfulTime)
	}
	for i := range snap.Jobs {
		job := &snap.Jobs[i]
		if job.OwnerKind != "CronJob" {
			continue
		}
		key := job.Namespace + "/" + job.OwnerName
		if failure, ok := job.Failure(); !ok {
			if job.IsComplete() {
				succeeded(key, job.FinishTime)
			}
		} else if failure.At.After(f.failedAt[key]) {
			f.failed[key], f.failedAt[key] = job, failure.At
		}
	}
	return f
}

// lasting 这个失败的 Job 现在还算不算：定时任务建的，算到它有一次更晚的成功，接连失败的只按最近一次；
// 独立的 Job、定时任务已经删掉或暂停的（不会再有下一次），只算判定失败后 RecentJobFailureWindow
func (f cronFailures) lasting(job *cluster.Job, failedAt, observed time.Time) bool {
	if job.OwnerKind == "CronJob" {
		key := job.Namespace + "/" + job.OwnerName
		if f.failed[key] != job || f.succeeded[key].After(failedAt) {
			return false
		}
		if f.active[key] {
			return true
		}
	}
	return observed.Sub(failedAt) <= RecentJobFailureWindow // 条件时刻比采集时刻晚（两边时钟差）的算刚失败
}

// UnrecoveredCronJobs 最近一次没跑成、失败的 Job 已经不在快照里（到了保留的个数或时间、人删的）的定时任务：
// 没暂停、上次成功早于上次开始。只看定时任务说不清是失败了还是没记上，调用方要自己知道它失败过（事件还开着）才能拿它接着算
func UnrecoveredCronJobs(snap *cluster.ClusterSnapshot) map[string]*cluster.CronJob {
	f := cronFailuresOf(snap)
	out := map[string]*cluster.CronJob{}
	for i := range snap.CronJobs {
		c := &snap.CronJobs[i]
		key := c.Namespace + "/" + c.Name
		if c.Suspend || f.failed[key] != nil || c.LastScheduleTime == nil || !f.succeeded[key].Before(*c.LastScheduleTime) {
			continue
		}
		out[aiops.EntityKey(c.Namespace, "cronjob", c.Name)] = c
	}
	return out
}

// CronJobStillFailed 失败的 Job 已被清理、之后还没成功过的定时任务出的信号，落在定时任务自己身上
func CronJobStillFailed(cronJobKey string, now int64) *aiops.AnomalyResult {
	r := jobFailedAnomaly(cronJobKey, now)
	r.Detail = "上一次没跑成（那个 Job 已经被清理），之后还没有成功过"
	return r
}

func jobFailedAnomaly(entityKey string, now int64) *aiops.AnomalyResult {
	return &aiops.AnomalyResult{EntityKey: entityKey, MetricName: JobFailedMetric, CurrentValue: jobFailedScore, Deviation: jobFailedScore * 10,
		Score: jobFailedScore, IsAnomaly: true, DetectedAt: now}
}
