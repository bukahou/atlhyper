package changes

import (
	"encoding/json"
	"sort"
	"time"
)

// change 比对出来的一条变更（还没分配编号与集群）
type change struct {
	kind      string
	entityKey string
	detail    map[string]any
}

// imageChange 一个容器的镜像前后
type imageChange struct {
	Container string `json:"container"`
	From      string `json:"from"`
	To        string `json:"to"`
}

type intChange struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// 采集器类别名（与 Agent 的 collectorFor 一致）
const (
	staleDeployments  = "deployments"
	staleStatefulSets = "statefulsets"
	staleDaemonSets   = "daemonsets"
	staleConfigMaps   = "configmaps"
	staleSecrets      = "secrets"
	staleJobs         = "jobs"
	staleNodes        = "nodes"
)

// workloadStaleKind 实体键里的类型 → 采集器类别
var workloadStaleKind = map[string]string{"deployment": staleDeployments, "statefulset": staleStatefulSets, "daemonset": staleDaemonSets}

// diffStates 比对两份状态；本轮没采到的类别不比（避免把「没采到」当成「变了」）。
// 只比两边都在的对象：新建与删除不算变更（发布、扩缩容等只对已有对象有意义）；
// 唯一的例外是新出现的 Job：由 CronJob 创建的记一次「定时任务开始」，到手时已结束的再记一次「结束」。
func diffStates(prev, curr snapshotState) []change {
	var out []change
	for key, now := range curr.workloads {
		if curr.stale[workloadStaleKind[entityType(key)]] {
			continue
		}
		before, ok := prev.workloads[key]
		if !ok {
			continue
		}
		envFromChanged := prev.envFromSeen && curr.envFromSeen && before.envFrom != now.envFrom
		if before.template != now.template || envFromChanged {
			out = append(out, change{kind: KindRollout, entityKey: key, detail: rolloutDetail(before, now)})
		}
		if now.scalable && before.replicas != now.replicas {
			out = append(out, change{kind: KindScale, entityKey: key, detail: map[string]any{"replicas": intChange{int64(before.replicas), int64(now.replicas)}}})
		}
	}
	for key, rv := range curr.configs {
		kind := entityType(key)
		if (kind == "configmap" && curr.stale[staleConfigMaps]) || (kind == "secret" && curr.stale[staleSecrets]) {
			continue
		}
		before, ok := prev.configs[key]
		if ok && before != "" && rv != "" && before != rv {
			out = append(out, change{kind: KindConfigChanged, entityKey: key, detail: map[string]any{"kind": kind}})
		}
	}
	if !curr.stale[staleJobs] && !prev.jobsUnseen {
		for key, now := range curr.jobs {
			before, existed := prev.jobs[key]
			if !existed && now.cronJobKey != "" {
				out = append(out, change{kind: KindCronJobStarted, entityKey: now.cronJobKey, detail: map[string]any{"job": entityName(key)}})
			}
			if now.finished && (!existed || !before.finished) {
				out = append(out, change{kind: KindJobFinished, entityKey: key, detail: jobFinishedDetail(now)})
			}
		}
	}
	if !curr.stale[staleNodes] {
		for key, cordoned := range curr.nodes {
			before, ok := prev.nodes[key]
			if !ok || before == cordoned {
				continue
			}
			kind := KindNodeUncordoned
			if cordoned {
				kind = KindNodeCordoned
			}
			out = append(out, change{kind: kind, entityKey: key, detail: map[string]any{}})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].entityKey != out[j].entityKey {
			return out[i].entityKey < out[j].entityKey
		}
		return out[i].kind < out[j].kind
	})
	return out
}

// carryStale 本轮没采到的类别沿用上一份的状态，下一轮采到时才和真正的上一份比
func carryStale(prev, curr snapshotState) snapshotState {
	for key, ws := range prev.workloads {
		if curr.stale[workloadStaleKind[entityType(key)]] {
			curr.workloads[key] = ws
		}
	}
	for key, rv := range prev.configs {
		kind := entityType(key)
		if (kind == "configmap" && curr.stale[staleConfigMaps]) || (kind == "secret" && curr.stale[staleSecrets]) {
			curr.configs[key] = rv
		}
	}
	if curr.stale[staleJobs] {
		curr.jobs, curr.jobsUnseen = prev.jobs, prev.jobsUnseen
	}
	if curr.stale[staleNodes] {
		curr.nodes = prev.nodes
	}
	return curr
}

func rolloutDetail(before, now workloadState) map[string]any {
	detail := map[string]any{}
	images := []imageChange{}
	for name, img := range now.images {
		if old, ok := before.images[name]; ok && old != img {
			images = append(images, imageChange{Container: name, From: old, To: img})
		}
	}
	sort.Slice(images, func(i, j int) bool { return images[i].Container < images[j].Container })
	if len(images) > 0 {
		detail["images"] = images
	}
	for name, sig := range now.resources {
		if old, ok := before.resources[name]; ok && old != sig {
			detail["resourcesChanged"] = true
			break
		}
	}
	if before.envCount != now.envCount {
		detail["envCount"] = intChange{int64(before.envCount), int64(now.envCount)}
	} else if before.envs != now.envs {
		detail["envChanged"] = true // 个数没变、值或名字改了（值不进记录）
	}
	if before.restartedAt != now.restartedAt && now.restartedAt != "" {
		detail["restarted"] = true
	}
	return detail
}

func jobFinishedDetail(j jobState) map[string]any {
	detail := map[string]any{"result": "succeeded"}
	if j.failed {
		detail["result"] = "failed"
	}
	if j.startTime != nil && j.finishTime != nil && !j.finishTime.Before(*j.startTime) {
		detail["durationSeconds"] = int64(j.finishTime.Sub(*j.startTime) / time.Second)
	}
	return detail
}

func encodeDetail(detail map[string]any) string {
	b, err := json.Marshal(detail)
	if err != nil || len(detail) == 0 {
		return "{}"
	}
	return string(b)
}
