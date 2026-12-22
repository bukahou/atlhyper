package baseline

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// JobFailedMetric 确定性信号「Job 失败」的指标名
const JobFailedMetric = "job_failed"

// RecentJobFailureWindow Job 判定失败后这么久内出信号。
// 失败是一次性的：之后 Job 留在历史里（定时任务默认留最近一次失败的），一直报就会让事件永远不恢复；
// 窗口要盖住「建事件 2 分钟 + 升级 5 分钟」再留余量，否则失败结束得干脆利落的 Job 升不上事件中
const RecentJobFailureWindow = 15 * time.Minute

// jobFailedScore 与反复崩溃同档：确定坏了
const jobFailedScore = 0.90

// maxJobPodReasons 原文里最多写几个容器结束的原因
const maxJobPodReasons = 3

// extractJobFailures Job 判定失败（Failed / FailureTarget 条件，见 cluster.Job.Failure）后窗口内出一条确定性异常，落在 Job 上。
// 主体按 subject.ResolveSubjects 归到它的定时任务（没有的归 Job 自己）。
// 判断「多久以前」用快照的采集时刻；还在跑、正常跑完、在退避等重试、早就失败留在历史里的都不出
func extractJobFailures(snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	observed := snap.FetchedAt
	if observed.IsZero() {
		observed = time.Unix(now, 0)
	}
	var results []*aiops.AnomalyResult
	for i := range snap.Jobs {
		job := &snap.Jobs[i]
		failure, failed := job.Failure()
		if !failed || failure.At.IsZero() {
			continue // 不知道什么时候失败的：当成历史，不报
		}
		if observed.Sub(failure.At) > RecentJobFailureWindow {
			continue // 条件时刻比采集时刻晚（两边时钟差）的算刚失败
		}
		results = append(results, &aiops.AnomalyResult{
			EntityKey:    aiops.EntityKey(job.Namespace, "job", job.Name),
			MetricName:   JobFailedMetric,
			CurrentValue: jobFailedScore,
			Deviation:    jobFailedScore * 10,
			Score:        jobFailedScore,
			IsAnomaly:    true,
			DetectedAt:   now,
			Detail:       jobFailureDetail(snap, job, failure, aiops.ReasonWords),
			ModelDetail:  jobFailureDetail(snap, job, failure, aiops.ReasonForModel),
			Reason:       failure.Reason,
		})
	}
	return results
}

// jobFailureDetail 「<Job> <失败原因>（<说明>）；容器 <名>: <结束原因>…」，原因码按 words 写
func jobFailureDetail(snap *cluster.ClusterSnapshot, job *cluster.Job, failure cluster.JobFailure, words reasonWording) string {
	detail := job.Name + " " + words(aiops.SignalJobFailed, failure.Reason)
	if msg := strings.TrimSpace(failure.Message); msg != "" {
		detail += "（" + truncateRunes(msg, maxEventDetailRunes) + "）"
	}
	if reasons := jobPodReasons(snap, job, words); len(reasons) > 0 {
		detail += "；" + strings.Join(reasons, "；")
	}
	return detail
}

// jobPodReasons 这个 Job 的失败 Pod 还在快照里时（restartPolicy: Never 时留着），各容器为什么结束：
// 「容器 <名>: <原因>」，去重、最多 maxJobPodReasons 条。OnFailure 超限时 Pod 已被删掉，没有这一项
func jobPodReasons(snap *cluster.ClusterSnapshot, job *cluster.Job, words reasonWording) []string {
	var out []string
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if pod.Summary.Namespace != job.Namespace || pod.Summary.OwnerKind != "Job" || pod.Summary.OwnerName != job.Name || !pod.IsFailed() {
			continue
		}
		for _, c := range pod.Containers {
			reason := c.StateReason
			if c.State != "terminated" || reason == "" {
				continue
			}
			line := containerReasonLine(c.Name, reason, words)
			if !slices.Contains(out, line) {
				out = append(out, line)
			}
			if len(out) == maxJobPodReasons {
				return out
			}
		}
	}
	return out
}
