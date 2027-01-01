// converter_job.go Job 与 CronJob → cluster.Job / cluster.CronJob。

package k8s

import (
	"time"

	"AtlHyper/model/cluster"

	batchv1 "k8s.io/api/batch/v1"
)

// =============================================================================
// Job 转换
// =============================================================================

// ConvertJob 转换 K8s Job 到 model/cluster
func ConvertJob(k8sJob *batchv1.Job) cluster.Job {
	job := cluster.Job{
		CommonMeta: buildCommonMeta(
			string(k8sJob.UID),
			k8sJob.Name,
			k8sJob.Namespace,
			"Job",
			k8sJob.Labels,
			k8sJob.CreationTimestamp.Time,
		),
		Active:        k8sJob.Status.Active,
		Succeeded:     k8sJob.Status.Succeeded,
		Failed:        k8sJob.Status.Failed,
		FieldManagers: fieldManagersOf(k8sJob.ManagedFields),
	}

	// 规格
	job.Completions = k8sJob.Spec.Completions
	job.Parallelism = k8sJob.Spec.Parallelism
	job.BackoffLimit = k8sJob.Spec.BackoffLimit

	// Pod 模板
	job.Template = convertPodTemplate(&k8sJob.Spec.Template.Spec)

	// Conditions
	for _, c := range k8sJob.Status.Conditions {
		job.Conditions = append(job.Conditions, cluster.WorkloadCondition{
			Type:               string(c.Type),
			Status:             string(c.Status),
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: c.LastTransitionTime.Format(time.RFC3339),
		})
	}

	// Owner
	if len(k8sJob.OwnerReferences) > 0 {
		owner := k8sJob.OwnerReferences[0]
		job.OwnerKind = owner.Kind
		job.OwnerName = owner.Name
	}

	if k8sJob.Status.StartTime != nil {
		t := k8sJob.Status.StartTime.Time
		job.StartTime = &t
	}
	if k8sJob.Status.CompletionTime != nil {
		t := k8sJob.Status.CompletionTime.Time
		job.FinishTime = &t
		job.Complete = true
	}

	return job
}

// =============================================================================
// CronJob 转换
// =============================================================================

// ConvertCronJob 转换 K8s CronJob 到 model/cluster
func ConvertCronJob(k8sCj *batchv1.CronJob) cluster.CronJob {
	cj := cluster.CronJob{
		CommonMeta: buildCommonMeta(
			string(k8sCj.UID),
			k8sCj.Name,
			k8sCj.Namespace,
			"CronJob",
			k8sCj.Labels,
			k8sCj.CreationTimestamp.Time,
		),
		Schedule:          k8sCj.Spec.Schedule,
		Suspend:           k8sCj.Spec.Suspend != nil && *k8sCj.Spec.Suspend,
		ConcurrencyPolicy: string(k8sCj.Spec.ConcurrencyPolicy),
		ActiveJobs:        int32(len(k8sCj.Status.Active)),
	}

	if k8sCj.Spec.TimeZone != nil {
		cj.TimeZone = *k8sCj.Spec.TimeZone
	}

	// 历史保留限制
	cj.SuccessfulJobsHistoryLimit = k8sCj.Spec.SuccessfulJobsHistoryLimit
	cj.FailedJobsHistoryLimit = k8sCj.Spec.FailedJobsHistoryLimit

	// Pod 模板（从 JobTemplate.Spec.Template 提取）
	cj.Template = convertPodTemplate(&k8sCj.Spec.JobTemplate.Spec.Template.Spec)

	if k8sCj.Status.LastScheduleTime != nil {
		t := k8sCj.Status.LastScheduleTime.Time
		cj.LastScheduleTime = &t
	}
	if k8sCj.Status.LastSuccessfulTime != nil {
		t := k8sCj.Status.LastSuccessfulTime.Time
		cj.LastSuccessfulTime = &t
	}

	return cj
}
