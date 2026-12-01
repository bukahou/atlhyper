// atlhyper_master_v2/model/convert/cronjob.go
// cluster.CronJob → model.CronJobItem 转换函数
package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// CronJobItem 转换为列表项
func CronJobItem(src *cluster.CronJob) model.CronJobItem {
	return model.CronJobItem{
		Name:               src.Name,
		Namespace:          src.Namespace,
		Schedule:           src.Schedule,
		Suspend:            src.Suspend,
		ActiveJobs:         src.ActiveJobs,
		LastScheduleTime:   formatTimePtr(src.LastScheduleTime),
		LastSuccessfulTime: formatTimePtr(src.LastSuccessfulTime),
		CreatedAt:          src.CreatedAt.Format(timeFormat),
		Age:                formatAge(src.CreatedAt),
	}
}

// CronJobItems 转换多个 CronJob 为列表项
func CronJobItems(src []cluster.CronJob) []model.CronJobItem { return CronJobItemsWithJobs(src, nil) }

// CronJobItemsWithJobs 同上，并从集群里的 Job 找出每个定时任务最近一次跑的情况
func CronJobItemsWithJobs(src []cluster.CronJob, jobs []cluster.Job) []model.CronJobItem {
	if src == nil {
		return []model.CronJobItem{}
	}
	latest := map[string]*cluster.Job{} // namespace/cronjob → 开始得最晚的 Job
	for i := range jobs {
		j := &jobs[i]
		if j.OwnerKind != "CronJob" || j.OwnerName == "" {
			continue
		}
		key := j.Namespace + "/" + j.OwnerName
		if cur, ok := latest[key]; !ok || jobStart(j).After(jobStart(cur)) {
			latest[key] = j
		}
	}
	result := make([]model.CronJobItem, len(src))
	for i := range src {
		result[i] = CronJobItem(&src[i])
		if j, ok := latest[src[i].Namespace+"/"+src[i].Name]; ok {
			result[i].LastRun = &model.CronJobLastRun{
				At:              jobStart(j).UTC().Format(timeFormat),
				Result:          model.JobResult{Code: jobResult(j)},
				DurationSeconds: jobDuration(j),
			}
		}
	}
	return result
}

func jobStart(j *cluster.Job) time.Time {
	if j.StartTime != nil {
		return *j.StartTime
	}
	return j.CreatedAt
}

// CronJobDetail 转换为详情
func CronJobDetail(src *cluster.CronJob) model.CronJobDetail {
	detail := model.CronJobDetail{
		Name:      src.Name,
		Namespace: src.Namespace,
		UID:       src.UID,
		OwnerKind: src.OwnerKind,
		OwnerName: src.OwnerName,
		CreatedAt: src.CreatedAt.Format(timeFormat),
		Age:       formatAge(src.CreatedAt),

		Schedule:          src.Schedule,
		Suspend:           src.Suspend,
		ConcurrencyPolicy: src.ConcurrencyPolicy,
		ActiveJobs:        src.ActiveJobs,

		SuccessfulJobsHistoryLimit: src.SuccessfulJobsHistoryLimit,
		FailedJobsHistoryLimit:     src.FailedJobsHistoryLimit,

		LastScheduleTime:   formatTimePtr(src.LastScheduleTime),
		LastSuccessfulTime: formatTimePtr(src.LastSuccessfulTime),
		LastScheduleAgo:    formatTimeAgo(src.LastScheduleTime),
		LastSuccessAgo:     formatTimeAgo(src.LastSuccessfulTime),

		Labels: src.Labels,
	}

	// Pod 模板
	if len(src.Template.Containers) > 0 {
		detail.Template = src.Template
	}

	return detail
}
