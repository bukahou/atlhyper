// atlhyper_master_v2/aiops/enricher/job_state.go
// 后台分析上下文：事件涉及 Job 的状态（为什么失败、Pod 怎么结束的）
package investigation

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/shared/untrusted"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

const (
	maxJobStateEntries = 3 // 最多带几个 Job
	maxJobStatePods    = 3 // 每个 Job 最多带几个 Pod
)

// buildJobStateContext 事件中 Job 类实体的状态：结果（失败时 K8s 的原因、信息与时刻）、失败次数与重试上限、
// 还留着的 Pod 里各容器的状态（与 Pod 容器状态同一种写法）。没有快照或找不到 Job 时为空串
// loc 是显示时区（失败的时刻按它写）
func buildJobStateContext(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity, loc *time.Location) string {
	if snap == nil {
		return ""
	}
	jobs := make(map[string]*cluster.Job, len(snap.Jobs))
	for i := range snap.Jobs {
		j := &snap.Jobs[i]
		jobs[j.Namespace+"/"+j.Name] = j
	}

	var b strings.Builder
	n := 0
	for _, e := range entities {
		ns, entityType, name := aiops.SplitEntityKey(e.EntityKey)
		if entityType != "job" {
			continue
		}
		job := jobs[ns+"/"+name]
		if job == nil {
			continue
		}
		if n == maxJobStateEntries {
			break
		}
		n++
		fmt.Fprintf(&b, "%s:\n", e.EntityKey)
		if job.OwnerKind == "CronJob" && job.OwnerName != "" {
			b.WriteString("  属于定时任务 " + job.OwnerName + "\n")
		}
		b.WriteString("  " + describeJobResult(job, loc) + "\n")
		writeJobPods(&b, snap, job)
	}
	return b.String()
}

// describeJobResult 一行：结果 | 失败的 Pod 数 | 重试上限
func describeJobResult(job *cluster.Job, loc *time.Location) string {
	var result string
	if f, ok := job.Failure(); ok {
		result = "结果 失败：" + f.Reason
		if msg := untrusted.Line(f.Message); msg != "" {
			result += "（" + msg + "）"
		}
		if !f.At.IsZero() {
			result += " @ " + modeltime.Stamp(f.At, loc)
		}
	} else if job.IsComplete() {
		result = "结果 完成"
	} else if job.IsRunning() {
		result = "结果 还在跑"
	} else {
		result = "结果 还没开始"
	}
	result += fmt.Sprintf(" | 失败的 Pod %d 个", job.Failed)
	if job.BackoffLimit != nil {
		result += fmt.Sprintf(" | 重试上限 %d", *job.BackoffLimit)
	}
	return result
}

// writeJobPods 这个 Job 还留着的 Pod（restartPolicy: Never 时失败的 Pod 留着；OnFailure 超限后已被删）
func writeJobPods(b *strings.Builder, snap *cluster.ClusterSnapshot, job *cluster.Job) {
	n := 0
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if pod.Summary.Namespace != job.Namespace || pod.Summary.OwnerKind != "Job" || pod.Summary.OwnerName != job.Name {
			continue
		}
		if n == maxJobStatePods {
			return
		}
		n++
		fmt.Fprintf(b, "  Pod %s（%s）:\n", pod.Summary.Name, pod.Status.Phase)
		for _, c := range pod.Containers {
			b.WriteString("  " + describeContainer(c, incidentRound{}))
		}
	}
	if n == 0 {
		b.WriteString("  Pod：已不在集群里（OnFailure 超过重试上限后会被删掉）\n")
	}
}
