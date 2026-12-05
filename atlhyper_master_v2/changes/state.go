package changes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// snapshotState 一份快照里和变更有关的部分（只留比对要用的，不留内容）
type snapshotState struct {
	workloads map[string]workloadState // 实体键 → 状态
	configs   map[string]string        // 实体键 → resourceVersion
	jobs      map[string]jobState
	nodes     map[string]bool // 实体键 → 是否被封锁
	stale     map[string]bool // 本轮没采到的类别（这些类别沿用上一份状态，不比对）
	// jobsUnseen 还没采到过 Job（基线那份就没采到，之后一直沿用）：第一次采到的那份只当 Job 的基线，不比对。
	// Job 按「上一份里没有」判新开始 / 刚结束，拿空基线比会把已有的 Job 全记一遍
	jobsUnseen bool
	// envFromSeen 这一份里有工作负载带 envFrom（旧版 Agent 不报 envFrom）：两份都带时才比 envFrom，
	// 免得 Agent 升级后第一份把每个用 envFrom 的工作负载都记成一次发布
	envFromSeen bool
	// at 这份快照的时刻
	at time.Time
	// hpasKnown 这一份的 HPA 可以当真（Agent 带了这一类且这一轮采到了）；hpas 工作负载实体键 → 管它的 HPA
	hpasKnown bool
	hpas      map[string]hpaState
}

// hpaState 管这个工作负载的 HPA：名字与上次调整副本数的时刻（从没调过为 nil）
type hpaState struct {
	name      string
	lastScale *time.Time
}

type workloadState struct {
	replicas    int32             // 期望副本数；DaemonSet 不比
	scalable    bool              // 有副本数可比
	images      map[string]string // 容器名 → 镜像
	resources   map[string]string // 容器名 → requests/limits 的签名
	envCount    int
	envs        string // 各容器环境变量（名字与值）的签名：个数没变、值改了时用（值不留原文）
	restartedAt string // 滚动重启时 kubectl / AtlHyper 写进 Pod 模板注解的时刻
	template    string // Pod 模板除 envFrom 外的签名（环境变量的值只进签名，不留原文）
	envFrom     string // 各容器 envFrom 的签名
	// hasEnvFrom 有容器带 envFrom
	hasEnvFrom bool
	// seenAt 最后一次真正采到它的快照时刻（这一类没采到、沿用旧状态时不变）：判扩缩容是谁调的从这里算起
	seenAt time.Time
}

type jobState struct {
	cronJobKey string // 由 CronJob 创建时为 CronJob 的实体键
	finished   bool
	failed     bool
	startTime  *time.Time
	finishTime *time.Time
}

func newSnapshotState(snap *cluster.ClusterSnapshot) snapshotState {
	st := snapshotState{
		workloads: map[string]workloadState{},
		configs:   map[string]string{},
		jobs:      map[string]jobState{},
		nodes:     map[string]bool{},
		stale:     map[string]bool{},
		at:        snap.FetchedAt,
		hpasKnown: snap.HPAsCollected(),
		hpas:      map[string]hpaState{},
	}
	for _, k := range snap.StaleKinds {
		st.stale[k.Kind] = true
	}
	if st.hpasKnown {
		for i := range snap.HPAs {
			h := &snap.HPAs[i]
			key := aiops.EntityKey(h.Namespace, strings.ToLower(h.TargetKind), h.TargetName)
			if owner := snap.HPAFor(h.TargetKind, h.Namespace, h.TargetName); owner == h { // 几个指着同一个对象时取 HPAFor 选的那个
				st.hpas[key] = hpaState{name: h.Name, lastScale: h.LastScaleTime}
			}
		}
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		st.workloads[aiops.EntityKey(d.Summary.Namespace, "deployment", d.Summary.Name)] =
			newWorkloadState(desiredReplicas(d.Spec.Replicas, d.Summary.Replicas), true, d.Template)
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		st.workloads[aiops.EntityKey(s.Summary.Namespace, "statefulset", s.Summary.Name)] =
			newWorkloadState(desiredReplicas(s.Spec.Replicas, s.Summary.Replicas), true, s.Template)
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		st.workloads[aiops.EntityKey(d.Summary.Namespace, "daemonset", d.Summary.Name)] = newWorkloadState(0, false, d.Template)
	}
	for key, ws := range st.workloads {
		ws.seenAt = snap.FetchedAt
		st.workloads[key] = ws
		st.envFromSeen = st.envFromSeen || ws.hasEnvFrom
	}
	for _, c := range snap.ConfigMaps {
		st.configs[aiops.EntityKey(c.Namespace, "configmap", c.Name)] = c.ResourceVersion
	}
	for _, s := range snap.Secrets {
		st.configs[aiops.EntityKey(s.Namespace, "secret", s.Name)] = s.ResourceVersion
	}
	for i := range snap.Jobs {
		j := &snap.Jobs[i]
		js := jobState{finished: j.Complete || j.IsFailed(), failed: j.IsFailed(), startTime: j.StartTime, finishTime: j.FinishTime}
		if j.OwnerKind == "CronJob" && j.OwnerName != "" {
			js.cronJobKey = aiops.EntityKey(j.Namespace, "cronjob", j.OwnerName)
		}
		st.jobs[aiops.EntityKey(j.Namespace, "job", j.Name)] = js
	}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		st.nodes[aiops.EntityKey("", "node", n.Summary.Name)] = n.Spec.Unschedulable
	}
	return st
}

func desiredReplicas(spec *int32, observed int32) int32 {
	if spec != nil {
		return *spec
	}
	return observed
}

func newWorkloadState(replicas int32, scalable bool, tpl cluster.PodTemplate) workloadState {
	ws := workloadState{replicas: replicas, scalable: scalable, images: map[string]string{}, resources: map[string]string{}}
	ws.template, ws.envFrom, ws.hasEnvFrom = templateSignatures(tpl)
	ws.restartedAt = tpl.Annotations[restartedAtAnnotation]
	envs := make([][]cluster.EnvVar, 0, len(tpl.Containers))
	for _, c := range tpl.Containers {
		envs = append(envs, c.Envs)
	}
	ws.envs = signature(envs)
	for _, c := range tpl.Containers {
		ws.images[c.Name] = c.Image
		ws.resources[c.Name] = signature(struct {
			Requests map[string]string
			Limits   map[string]string
		}{c.Requests, c.Limits})
		ws.envCount += len(c.Envs)
	}
	return ws
}

// restartedAtAnnotation 滚动重启写进 Pod 模板的注解（kubectl rollout restart 与 Agent 的重启是同一个键）
const restartedAtAnnotation = "kubectl.kubernetes.io/restartedAt"

// templateSignatures Pod 模板除 envFrom 外的签名、envFrom 的签名、有没有 envFrom（不改传进来的模板）
func templateSignatures(tpl cluster.PodTemplate) (template, envFrom string, has bool) {
	containers := make([]cluster.ContainerDetail, len(tpl.Containers))
	froms := make([][]cluster.EnvFromSource, len(tpl.Containers))
	for i, c := range tpl.Containers {
		froms[i] = c.EnvFrom
		has = has || len(c.EnvFrom) > 0
		c.EnvFrom = nil
		containers[i] = c
	}
	tpl.Containers = containers
	return signature(tpl), signature(froms), has
}

// signature 结构的摘要：只用于判断前后是否相同，不落库、不外传
func signature(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
