// atlhyper_master_v2/model/convert/job.go
// cluster.Job → model.JobItem 转换函数
package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// JobItem 转换为列表项
func JobItem(src *cluster.Job) model.JobItem {
	return model.JobItem{
		Name:            src.Name,
		Namespace:       src.Namespace,
		Active:          src.Active,
		Succeeded:       src.Succeeded,
		Failed:          src.Failed,
		Complete:        src.Complete,
		StartTime:       formatTimePtr(src.StartTime),
		FinishTime:      formatTimePtr(src.FinishTime),
		CreatedAt:       src.CreatedAt.Format(timeFormat),
		Age:             formatAge(src.CreatedAt),
		DurationSeconds: jobDuration(src),
		Result:          model.JobResult{Code: JobResult(src)},
	}
}

// JobResult Job 的结果代码（清单与抽屉顶上那句共用）
func JobResult(j *cluster.Job) string {
	switch {
	case j.IsComplete():
		return model.JobSucceeded
	case j.IsFailed():
		return model.JobFailed
	case j.IsRunning():
		return model.JobRunning
	}
	return model.JobPending
}

func jobDuration(j *cluster.Job) *int64 {
	if j.StartTime == nil || j.FinishTime == nil || j.FinishTime.Before(*j.StartTime) {
		return nil
	}
	d := int64(j.FinishTime.Sub(*j.StartTime) / time.Second)
	return &d
}

// JobItems 转换多个 Job 为列表项
func JobItems(src []cluster.Job) []model.JobItem {
	if src == nil {
		return []model.JobItem{}
	}
	result := make([]model.JobItem, len(src))
	for i := range src {
		result[i] = JobItem(&src[i])
	}
	return result
}

// JobDetail 转换为详情
func JobDetail(src *cluster.Job) model.JobDetail {
	detail := model.JobDetail{
		Name:      src.Name,
		Namespace: src.Namespace,
		UID:       src.UID,
		OwnerKind: src.OwnerKind,
		OwnerName: src.OwnerName,
		CreatedAt: src.CreatedAt.Format(timeFormat),
		Age:       formatAge(src.CreatedAt),

		Status:    jobStatus(src),
		Active:    src.Active,
		Succeeded: src.Succeeded,
		Failed:    src.Failed,

		Completions:  src.Completions,
		Parallelism:  src.Parallelism,
		BackoffLimit: src.BackoffLimit,

		StartTime:  formatTimePtr(src.StartTime),
		FinishTime: formatTimePtr(src.FinishTime),
		Duration:   formatDuration(src.StartTime, src.FinishTime),

		Labels: src.Labels,
	}

	// Pod 模板
	if len(src.Template.Containers) > 0 {
		detail.Template = src.Template
	}

	// Conditions
	if len(src.Conditions) > 0 {
		detail.Conditions = src.Conditions
	}

	return detail
}

// jobStatus 计算 Job 状态文本
func jobStatus(src *cluster.Job) string {
	if src.Complete {
		return "Complete"
	}
	if src.Active > 0 {
		return "Running"
	}
	if src.Failed > 0 {
		return "Failed"
	}
	return "Complete"
}
