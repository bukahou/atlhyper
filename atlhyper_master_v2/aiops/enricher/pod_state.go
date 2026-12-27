// atlhyper_master_v2/aiops/enricher/pod_state.go
// 后台分析上下文：事件涉及 Pod 的容器状态（A10）
//
// 后台分析不能调工具，只看得到风险与时间线，原因只能写「未知（证据不足）」。
// Agent 快照里本就有每个容器的当前状态与上次终止的原因 —— 带进上下文，零额外查询。
// 日志不在这一节：初步看法另有「退出过的容器最后的日志」（last_run_logs.go），深入调查自己读。
package enricher

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
)

const maxPodStateEntries = 5 // 最多带几个 Pod

// buildPodStateContext 事件中 Pod 类实体的容器状态；无快照或找不到 Pod 时返回空串。
// startedAt 为事件开始：上一次退出早于它（超过 baseline.RecentCrashWindow）的写明不是这次的原因；零值不写。
// 有容器重启 0 次、没有上一次结束的记录时写 Pod 的创建时刻，创建晚于 startedAt 时写明之前实例的结束记录看不到
func buildPodStateContext(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity, round incidentRound) string {
	if snap == nil {
		return ""
	}
	pods := make(map[string]*cluster.Pod, len(snap.Pods))
	for i := range snap.Pods {
		p := &snap.Pods[i]
		pods[p.Summary.Namespace+"/"+p.Summary.Name] = p
	}
	replicaSets := make(map[string]*cluster.ReplicaSet, len(snap.ReplicaSets))
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		replicaSets[rs.Namespace+"/"+rs.Name] = rs
	}

	var b strings.Builder
	n := 0
	for _, e := range entities {
		ns, entityType, name := aiops.SplitEntityKey(e.EntityKey)
		if entityType != "pod" {
			continue
		}
		pod := pods[ns+"/"+name]
		if pod == nil {
			continue
		}
		if n == maxPodStateEntries {
			break
		}
		n++
		fmt.Fprintf(&b, "%s:\n", e.EntityKey)
		if owner := describeOwner(pod, replicaSets); owner != "" {
			b.WriteString("  " + owner + "\n")
		}
		if d, ok := pod.Deletion(); ok {
			b.WriteString("  " + aiops.DescribePodDeletion(d) + "\n")
		}
		if anyNoTerminationRecord(pod.Containers) {
			b.WriteString("  " + aiops.DescribePodInstance(pod.Summary.CreatedAt, round.start, round.startLabel()) + "\n")
		}
		for _, c := range pod.Containers {
			b.WriteString(describeContainer(c, round))
		}
	}
	return b.String()
}

// buildPreviousRunHint 事件 Pod（与容器状态一节同一批，最多 maxPodStateEntries 个）里被结束后又重启过的容器，每行一个；
// 原因与时刻在容器状态一节里，这里不重复。没有快照或没有这样的容器时为空串
func buildPreviousRunHint(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity) string {
	var b strings.Builder
	for _, pod := range snapshotIncidentPods(snap, entities) {
		for _, c := range pod.Containers {
			if c.RestartCount > 0 && c.LastTerminationReason != "" {
				fmt.Fprintf(&b, "- Pod %s/%s 的容器 %s\n", pod.Summary.Namespace, pod.Summary.Name, c.Name)
			}
		}
	}
	return b.String()
}

// snapshotIncidentPods 事件里的 Pod 类实体在快照里的 Pod（按实体顺序，最多 maxPodStateEntries 个）
func snapshotIncidentPods(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity) []*cluster.Pod {
	if snap == nil {
		return nil
	}
	pods := make(map[string]*cluster.Pod, len(snap.Pods))
	for i := range snap.Pods {
		p := &snap.Pods[i]
		pods[p.Summary.Namespace+"/"+p.Summary.Name] = p
	}
	var out []*cluster.Pod
	for _, e := range entities {
		ns, entityType, name := aiops.SplitEntityKey(e.EntityKey)
		if entityType != "pod" {
			continue
		}
		if pod := pods[ns+"/"+name]; pod != nil {
			out = append(out, pod)
		}
		if len(out) == maxPodStateEntries {
			break
		}
	}
	return out
}

// describeContainer 一行描述：当前状态 | 重启次数 | 上次退出（原因 @ 时间；重启 0 次且没有记录时写只说明这个实例上没有）。startedAt 不为零时，上次退出早于
// startedAt − baseline.RecentCrashWindow 的加一句「早于这次事件开始，不是这次的原因」（上一次退出的原因一直留在状态里，直到下一次退出）。
// ⛔ 不带终止信息的文字：容器可以把日志尾部写成终止信息（terminationMessagePolicy: FallbackToLogsOnError），属于凭据档，不交给 AI
func describeContainer(c cluster.PodContainerDetail, round incidentRound) string {
	state := c.State
	if c.StateReason != "" {
		state += "(" + c.StateReason + ")"
	}
	line := fmt.Sprintf("  容器 %s: 当前 %s | 重启 %d 次", c.Name, state, c.RestartCount)
	if c.LastTerminationReason != "" {
		line += " | 上次退出: " + c.LastTerminationReason
		if c.LastTerminationTime != "" {
			line += " @ " + c.LastTerminationTime
		}
		line += round.terminationNote(c)
	} else if aiops.HasNoTerminationRecord(c.RestartCount, c.LastTerminationReason) {
		line += " | " + aiops.NoTerminationRecord
	}
	return line + " | " + describeLimits(c) + "\n"
}

// describeLimits 这个容器自己的内存、CPU 上限；没设的写明没设
func describeLimits(c cluster.PodContainerDetail) string {
	parts := make([]string, 0, 2)
	for _, one := range []struct{ key, set, unset string }{{"memory", "内存上限 ", "没设内存上限"}, {"cpu", "CPU 上限 ", "没设 CPU 上限"}} {
		if limit := c.Limits[one.key]; limit != "" {
			parts = append(parts, one.set+limit)
		} else {
			parts = append(parts, one.unset)
		}
	}
	return strings.Join(parts, "、")
}

// anyNoTerminationRecord 有容器重启 0 次且没有上一次结束的记录（这时要写 Pod 的创建时刻：重建过的 Pod 从 0 算）
func anyNoTerminationRecord(containers []cluster.PodContainerDetail) bool {
	for _, c := range containers {
		if aiops.HasNoTerminationRecord(c.RestartCount, c.LastTerminationReason) {
			return true
		}
	}
	return false
}

// describeOwner Pod 的归属工作负载：Pod → ReplicaSet → Deployment 按快照逐级解析。
// 曾把 ReplicaSet 名当成 Deployment 名写进报告；⛔ 解析不到时写「上级未知」，不靠去掉 hash 后缀猜名
func describeOwner(pod *cluster.Pod, replicaSets map[string]*cluster.ReplicaSet) string {
	kind, name, ns := pod.Summary.OwnerKind, pod.Summary.OwnerName, pod.Summary.Namespace
	if kind == "" || name == "" {
		return ""
	}
	if !cluster.IsBuiltinKind(kind) {
		return fmt.Sprintf("所属: %s %s/%s（自定义资源：AtlHyper 不记录它的变更，查对象的工具也读不了它；查变更与对象时按 Pod 查）", kind, ns, name)
	}
	if kind != "ReplicaSet" {
		return fmt.Sprintf("所属: %s %s/%s", kind, ns, name)
	}
	rs := replicaSets[ns+"/"+name]
	if rs == nil || rs.OwnerKind == "" || rs.OwnerName == "" {
		return fmt.Sprintf("所属: ReplicaSet %s（上级未知）", name)
	}
	return fmt.Sprintf("所属: %s %s/%s（经 ReplicaSet %s）", rs.OwnerKind, ns, rs.OwnerName, name)
}
