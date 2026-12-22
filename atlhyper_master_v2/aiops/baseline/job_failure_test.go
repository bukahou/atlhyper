package baseline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func failedJob(name string, failedAt time.Time, reason string) cluster.Job {
	return cluster.Job{
		CommonMeta: model_v3.CommonMeta{Namespace: "sim", Name: name, OwnerKind: "CronJob", OwnerName: "load"},
		Failed:     1,
		Conditions: []cluster.WorkloadCondition{{
			Type: cluster.JobConditionFailed, Status: "True", Reason: reason,
			Message: "Job has reached the specified backoff limit", LastTransitionTime: failedAt.UTC().Format(time.RFC3339),
		}},
	}
}

// Job 判定失败后一段时间内出一个确定性信号「Job 失败」，落在 Job 上，原因码单独一项（不从文字里取）；
// 还在跑的、正常跑完的、很久以前就失败了留在历史里的都不出
func TestExtractJobFailures(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 30, 0, 0, time.UTC)
	cases := []struct {
		name       string
		job        cluster.Job
		wantReason string // 空 = 不该出信号
	}{
		{"刚失败（超过重试上限）", failedJob("load-1", now.Add(-3*time.Minute), "BackoffLimitExceeded"), "BackoffLimitExceeded"},
		{"刚失败（超过期限）", failedJob("load-1", now.Add(-time.Minute), "DeadlineExceeded"), "DeadlineExceeded"},
		{"历史里很久以前的失败", failedJob("load-1", now.Add(-30*24*time.Hour), "BackoffLimitExceeded"), ""},
		{"还在跑", cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "sim", Name: "load-1"}, Active: 1}, ""},
		{"失败过一次、退避等重试", cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "sim", Name: "load-1"}, Failed: 1}, ""},
		{"正常跑完", cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "sim", Name: "load-1"}, Succeeded: 1, Complete: true}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := &cluster.ClusterSnapshot{FetchedAt: now, Jobs: []cluster.Job{tc.job}}
			got := findResult(ExtractDeterministicAnomalies(snap), "sim/job/load-1", "job_failed")
			if tc.wantReason == "" {
				if got != nil {
					t.Errorf("不该出信号，实际 %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("应出「Job 失败」信号")
			}
			if got.Reason != tc.wantReason || !got.IsAnomaly || got.Score < 0.85 {
				t.Errorf("信号 = %+v", got)
			}
		})
	}
}

// 失败的 Pod 还在时（restartPolicy: Never），原文带上它的容器为什么结束（OOM 的原因在当前状态里，不在上一次终止里）
func TestExtractJobFailures_PodReason(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 30, 0, 0, time.UTC)
	pod := makePodWithOwner("sim", "load-1-abcde", "Failed", 0, "Job", "load-1",
		makeContainer("runner", "terminated", "OOMKilled", false, 0, ""))
	snap := &cluster.ClusterSnapshot{FetchedAt: now, Jobs: []cluster.Job{failedJob("load-1", now.Add(-time.Minute), "BackoffLimitExceeded")}, Pods: []cluster.Pod{pod}}
	got := findResult(ExtractDeterministicAnomalies(snap), "sim/job/load-1", "job_failed")
	if got == nil {
		t.Fatal("应出「Job 失败」信号")
	}
	if !strings.Contains(got.Detail, "重试次数用完") || !strings.Contains(got.Detail, "runner") || !strings.Contains(got.Detail, "内存超限被终止") ||
		strings.Contains(got.Detail, "BackoffLimitExceeded") || strings.Contains(got.Detail, "OOMKilled") {
		t.Errorf("原文应写出失败原因与容器结束的原因（写成话，不露原码）：%q", got.Detail)
	}
	// 失败结束的 Pod 本身不另出容器异常（Pod 留在历史里多久就会被判多久；失败由 Job 这一条报）
	if c := findResult(ExtractDeterministicAnomalies(snap), "sim/pod/load-1-abcde", "container_anomaly"); c != nil {
		t.Errorf("失败结束的 Job Pod 不该另出容器异常：%+v", c)
	}
}

// Job 失败给模型的原文：失败原因与容器结束原因都是 K8s 原名；给人的原文照旧是话（阳性对照）
func TestExtractJobFailures_ModelDetailKeepsK8sNames(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 30, 0, 0, time.UTC)
	job := failedJob("load-1", now.Add(-time.Minute), "BackoffLimitExceeded")
	job.Namespace = "ns-a"
	pod := makePodWithOwner("ns-a", "load-1-abcde", "Failed", 0, "Job", "load-1",
		makeContainer("runner", "terminated", "OOMKilled", false, 0, ""))
	snap := &cluster.ClusterSnapshot{FetchedAt: now, Jobs: []cluster.Job{job}, Pods: []cluster.Pod{pod}}
	got := findResult(ExtractDeterministicAnomalies(snap), "ns-a/job/load-1", "job_failed")
	if got == nil {
		t.Fatal("应出「Job 失败」信号")
	}
	if !strings.HasPrefix(got.ModelDetail, "load-1 BackoffLimitExceeded") || !strings.Contains(got.ModelDetail, "容器 runner: OOMKilled") ||
		strings.Contains(got.ModelDetail, "重试次数用完") || strings.Contains(got.ModelDetail, "内存超限被终止") {
		t.Errorf("给模型的原文应是 K8s 原名：%q", got.ModelDetail)
	}
	if strings.Replace(strings.Replace(got.ModelDetail, "BackoffLimitExceeded", "重试次数用完", 1), "OOMKilled", "内存超限被终止", 1) != got.Detail {
		t.Errorf("两句只差原因的写法：%q / %q", got.ModelDetail, got.Detail)
	}
}
