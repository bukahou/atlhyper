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
	// since 前一份真正看到这个对象的时刻（变更发生在 since 与这一份之间）
	since time.Time
	// restartOnly 发布：Pod 模板里只有重启注解变了；cron：作业是 CronJob 起的；jobClient：建这个 Job 的交互式客户端（认不出为空）
	restartOnly bool
	cron        bool
	jobClient   string
	// 判出来的来源（origin.go）；actor 只有 Argo 手动同步时有（Argo 记下的发起人）
	origin    string
	actor     string
	commandID string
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
		sidecars := sidecarsChanged(before.sidecars, now.sidecars)
		if before.template != now.template || envFromChanged || len(sidecars) > 0 {
			restartOnly := !envFromChanged && len(sidecars) == 0 && before.templateNoRestart == now.templateNoRestart &&
				before.restartedAt != now.restartedAt && now.restartedAt != ""
			detail := rolloutDetail(before, now, envFromChanged)
			addSidecarDetail(detail, before.sidecars, now.sidecars, sidecars)
			out = append(out, change{kind: KindRollout, entityKey: key, detail: detail, since: before.seenAt, restartOnly: restartOnly})
		}
		if now.scalable && before.replicas != now.replicas {
			detail := map[string]any{"replicas": intChange{int64(before.replicas), int64(now.replicas)}}
			scaledBy(detail, before.seenAt, curr, key)
			out = append(out, change{kind: KindScale, entityKey: key, detail: detail, since: before.seenAt})
		}
	}
	for key, rv := range curr.configs {
		kind := entityType(key)
		if (kind == "configmap" && curr.stale[staleConfigMaps]) || (kind == "secret" && curr.stale[staleSecrets]) {
			continue
		}
		before, ok := prev.configs[key]
		if ok && before != "" && rv != "" && before != rv {
			out = append(out, change{kind: KindConfigChanged, entityKey: key, detail: map[string]any{"kind": kind}, since: prev.at})
		}
	}
	if !curr.stale[staleJobs] && !prev.jobsUnseen {
		for key, now := range curr.jobs {
			before, existed := prev.jobs[key]
			if !existed && now.cronJobKey != "" {
				out = append(out, change{kind: KindCronJobStarted, entityKey: now.cronJobKey, detail: map[string]any{"job": entityName(key)}, since: prev.at, cron: true, jobClient: now.client})
			}
			if now.finished && (!existed || !before.finished) {
				out = append(out, change{kind: KindJobFinished, entityKey: key, detail: jobFinishedDetail(now), since: prev.at, cron: now.cronJobKey != "", jobClient: now.client})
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
			out = append(out, change{kind: kind, entityKey: key, detail: map[string]any{}, since: prev.at})
		}
	}
	out = append(out, diffPodImages(prev, curr)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].entityKey != out[j].entityKey {
			return out[i].entityKey < out[j].entityKey
		}
		return out[i].kind < out[j].kind
	})
	return out
}

// 副本数是谁调的（详情的 scaledBy）
const (
	ScaledByHPA     = "hpa"     // HPA 调的
	ScaledByManual  = "manual"  // 不是 HPA 调的（kubectl、git 同步、AtlHyper 的指令）
	ScaledByUnknown = "unknown" // 那一轮没采到 HPA，说不准
)

// hpaScaleSlack 认定「HPA 调的」时两头各放的余量（与其它 API Server 记下的时刻同一个余量）
const hpaScaleSlack = fieldTimeSlack

// scaledBy 副本数变了是谁调的：HPA 记下的上次调整时间落在「上次真正看到这个对象」与这一份快照之间（两头各放余量）算 HPA；
// 归 HPA 管但时间不在里面算手动（带上 HPA 的名字，页面提醒会被改回）；不归 HPA 管算手动；这一份的 HPA 不可信（旧版 Agent、
// 这一轮没采到）记不知道 —— ⛔ 不当成没有 HPA，否则会把 HPA 的扩缩容都记成手动
func scaledBy(detail map[string]any, since time.Time, curr snapshotState, key string) {
	if !curr.hpasKnown {
		detail["scaledBy"] = ScaledByUnknown
		return
	}
	h, ok := curr.hpas[key]
	if !ok {
		detail["scaledBy"] = ScaledByManual
		return
	}
	detail["hpa"] = h.name
	detail["scaledBy"] = ScaledByManual
	if t := h.lastScale; t != nil && !t.Before(since.Add(-hpaScaleSlack)) && !t.After(curr.at.Add(hpaScaleSlack)) {
		detail["scaledBy"] = ScaledByHPA
	}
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
			curr.configTraces[key] = prev.configTraces[key]
		}
	}
	if curr.stale[staleJobs] {
		curr.jobs, curr.jobsUnseen = prev.jobs, prev.jobsUnseen
	}
	if curr.stale[staleNodes] {
		curr.nodes = prev.nodes
	}
	if !curr.podsKnown {
		curr.pods, curr.podsUnseen = prev.pods, prev.podsUnseen
	}
	return curr
}

func rolloutDetail(before, now workloadState, envFromChanged bool) map[string]any {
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
	var parts []string
	for name, sig := range now.parts {
		if before.parts[name] != sig {
			parts = append(parts, name)
		}
	}
	if envFromChanged {
		parts = append(parts, PartEnvFrom)
	}
	if len(parts) > 0 {
		sort.Strings(parts)
		detail["parts"] = parts
	}
	return detail
}

func jobFinishedDetail(j jobState) map[string]any {
	detail := map[string]any{"result": JobSucceeded}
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
