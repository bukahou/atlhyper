package objectstate

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// 「Job 失败」的事件：调查的上下文里写出 Job 为什么失败（K8s 的原因与信息、重试上限、失败次数）
// 与它留着的 Pod 里各容器怎么结束的；不是 Job 的实体不写
func TestBuildJobStateContext(t *testing.T) {
	limit := int32(0)
	job := cluster.Job{
		CommonMeta:   kube.CommonMeta{Namespace: "sim", Name: "load-2", OwnerKind: "CronJob", OwnerName: "load"},
		Failed:       1,
		BackoffLimit: &limit,
		Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded",
			Message: "Job has reached the specified backoff limit", LastTransitionTime: "2026-12-06T00:00:00+00:00"}},
	}
	pod := casefiletest.PodWith("sim", "load-2-x", cluster.PodContainerDetail{Name: "runner", State: "terminated", StateReason: "OOMKilled"})
	pod.Summary.OwnerKind, pod.Summary.OwnerName = "Job", "load-2"
	pod.Status.Phase = "Failed"
	snap := &cluster.ClusterSnapshot{Jobs: []cluster.Job{job}, Pods: []cluster.Pod{pod, casefiletest.PodWith("sim", "other", cluster.PodContainerDetail{Name: "x", State: "running"})}}
	entities := []*database.AIOpsIncidentEntity{
		{EntityKey: "sim/job/load-2", Role: "root_cause"},
		{EntityKey: "sim/pod/other", Role: "affected"},
	}

	got := BuildJobStateContext(snap, entities, time.UTC)
	for _, want := range []string{"sim/job/load-2", "定时任务 load", "BackoffLimitExceeded", "Job has reached the specified backoff limit",
		"2026-12-06T00:00:00+00:00", "重试上限 0", "load-2-x", "容器 runner", "OOMKilled"} {
		if !strings.Contains(got, want) {
			t.Errorf("上下文缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "sim/pod/other") {
		t.Errorf("不是 Job 的实体不写：\n%s", got)
	}
	if BuildJobStateContext(nil, entities, time.UTC) != "" || BuildJobStateContext(snap, entities[1:], time.UTC) != "" {
		t.Error("没有快照、没有 Job 实体时为空串")
	}
}
