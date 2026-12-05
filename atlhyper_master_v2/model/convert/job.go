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

// jobDuration 用时：结束了是开始到结束；还在跑是开始到现在；没开始（或时间不合理）为 nil
func jobDuration(j *cluster.Job) *int64 {
	if j.StartTime == nil {
		return nil
	}
	end := time.Now()
	if j.FinishTime != nil {
		end = *j.FinishTime
	} else if !j.IsRunning() {
		return nil
	}
	if end.Before(*j.StartTime) {
		return nil
	}
	d := int64(end.Sub(*j.StartTime) / time.Second)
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

// jobStatus 计算 Job 状态文本
func jobStatus(src *cluster.Job) string {
	if src.Complete {
		return "Complete"
	}
	if src.Active > 0 {
		return "Running"
	}
	if src.IsFailed() {
		return "Failed"
	}
	return "Complete"
}
