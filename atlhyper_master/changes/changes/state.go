package changes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// snapshotState 一份快照里和变更有关的部分（只留比对要用的，不留内容）
type snapshotState struct {
	workloads map[string]workloadState // 实体键 → 状态
	configs   map[string]string        // 实体键 → resourceVersion
	// configTraces ConfigMap / Secret 上「谁改过它」的线索（判来源用）
	configTraces map[string]objectTrace
	jobs         map[string]jobState
	nodes        map[string]bool // 实体键 → 是否被封锁
	stale        map[string]bool // 本轮没采到的类别（这些类别沿用上一份状态，不比对）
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
	// podsKnown 这一轮的 Pod 是采到的；pods 实体键 → 各容器的镜像（没采到时沿用上一份）
	podsKnown bool
	pods      map[string]podImageState
	// podsUnseen 还没采到过 Pod（基线那份就没采到，之后一直沿用）：第一次采到的那份按库里的记录与模板比，不按空基线比
	podsUnseen bool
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
	// templateNoRestart 同上，但不算重启注解：前后相同而重启注解变了 = 只是滚动重启
	templateNoRestart string
	// parts Pod 模板各类设置的签名（发布时说出改了哪一类）
	parts   map[string]string
	envFrom string // 各容器 envFrom 的签名
	// hasEnvFrom 有容器带 envFrom
	hasEnvFrom bool
	// sidecars 各 sidecar 的状态（容器名 → 状态）；旧版 Agent 不带时为 nil（见 sidecar.go）
	sidecars map[string]workloadState
	// seenAt 最后一次真正采到它的快照时刻（这一类没采到、沿用旧状态时不变）：判扩缩容是谁调的从这里算起
	seenAt time.Time
	// trace 谁改过它的线索（判来源用）
	trace objectTrace
}

type jobState struct {
	cronJobKey string // 由 CronJob 创建时为 CronJob 的实体键
	client     string // 建过、改过它的交互式客户端（kubectl 等，按字段管理者认；不看时刻：建它的那一次早于作业开始）
	finished   bool
	failed     bool
	startTime  *time.Time
	finishTime *time.Time
}

func newSnapshotState(snap *cluster.ClusterSnapshot) snapshotState {
	st := snapshotState{
		workloads:    map[string]workloadState{},
		configs:      map[string]string{},
		configTraces: map[string]objectTrace{},
		jobs:         map[string]jobState{},
		nodes:        map[string]bool{},
		stale:        map[string]bool{},
		at:           snap.FetchedAt,
		hpasKnown:    snap.HPAsCollected(),
		hpas:         map[string]hpaState{},
		podsKnown:    snap.CollectionOf(cluster.StaleKindPods, snap.FetchedAt).State == cluster.CollectionCollected,
		pods:         map[string]podImageState{},
	}
	if st.podsKnown {
		st.pods = newPodImageStates(snap)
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
		ws := newWorkloadState(desiredReplicas(d.Spec.Replicas, d.Summary.Replicas), true, d.Template)
		ws.trace = newObjectTrace(snap, d.Annotations, d.Labels, d.FieldManagers)
		st.workloads[aiops.EntityKey(d.Summary.Namespace, "deployment", d.Summary.Name)] = ws
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		ws := newWorkloadState(desiredReplicas(s.Spec.Replicas, s.Summary.Replicas), true, s.Template)
		ws.trace = newObjectTrace(snap, s.Annotations, s.Labels, s.FieldManagers)
		st.workloads[aiops.EntityKey(s.Summary.Namespace, "statefulset", s.Summary.Name)] = ws
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		ws := newWorkloadState(0, false, d.Template)
		ws.trace = newObjectTrace(snap, d.Annotations, d.Labels, d.FieldManagers)
		st.workloads[aiops.EntityKey(d.Summary.Namespace, "daemonset", d.Summary.Name)] = ws
	}
	for key, ws := range st.workloads {
		ws.seenAt = snap.FetchedAt
		st.workloads[key] = ws
		st.envFromSeen = st.envFromSeen || ws.hasEnvFrom
	}
	for _, c := range snap.ConfigMaps {
		key := aiops.EntityKey(c.Namespace, "configmap", c.Name)
		st.configs[key] = c.ResourceVersion
		st.configTraces[key] = newObjectTrace(snap, nil, c.Labels, c.FieldManagers)
	}
	for _, s := range snap.Secrets {
		key := aiops.EntityKey(s.Namespace, "secret", s.Name)
		st.configs[key] = s.ResourceVersion
		st.configTraces[key] = newObjectTrace(snap, nil, s.Labels, s.FieldManagers)
	}
	for i := range snap.Jobs {
		j := &snap.Jobs[i]
		js := jobState{finished: j.Complete || j.IsFailed(), failed: j.IsFailed(), startTime: j.StartTime, finishTime: j.FinishTime}
		if j.OwnerKind == "CronJob" && j.OwnerName != "" {
			js.cronJobKey = aiops.EntityKey(j.Namespace, "cronjob", j.OwnerName)
		}
		js.client = manualClientOf(j.FieldManagers)
		st.jobs[aiops.EntityKey(j.Namespace, "job", j.Name)] = js
	}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		st.nodes[aiops.EntityKey("", "node", n.Summary.Name)] = n.Spec.Unschedulable
	}
	return st
}

// traceOf 这份状态里对象上「谁改过它」的线索（工作负载、ConfigMap / Secret；其余没有）
func (st snapshotState) traceOf(key string) objectTrace {
	if ws, ok := st.workloads[key]; ok {
		return ws.trace
	}
	return st.configTraces[key]
}

func desiredReplicas(spec *int32, observed int32) int32 {
	if spec != nil {
		return *spec
	}
	return observed
}

func newWorkloadState(replicas int32, scalable bool, tpl cluster.PodTemplate) workloadState {
	ws := workloadState{replicas: replicas, scalable: scalable, images: map[string]string{}, resources: map[string]string{}, sidecars: newSidecarStates(tpl)}
	tpl.Sidecars = nil // 另外比，不进下面这些签名
	ws.template, ws.envFrom, ws.hasEnvFrom = templateSignatures(tpl)
	ws.restartedAt = tpl.Annotations[restartedAtAnnotation]
	ws.templateNoRestart, _, _ = templateSignatures(withoutRestartAnnotation(tpl))
	ws.parts = templatePartSignatures(tpl)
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

// 发布时 Pod 模板里改了哪一类（详情的 parts；镜像、资源、环境变量、重启另有专门的项）
const (
	PartProbes         = "probes"         // 存活 / 就绪 / 启动探针
	PartVolumes        = "volumes"        // 卷与挂载
	PartCommand        = "command"        // 启动命令、参数、工作目录
	PartPorts          = "ports"          // 容器端口
	PartEnvFrom        = "envFrom"        // 整份引用的 ConfigMap / Secret
	PartScheduling     = "scheduling"     // 节点选择、容忍、亲和、运行时、主机网络、DNS
	PartServiceAccount = "serviceAccount" // 服务账号、拉镜像的凭据
	PartPodMetadata    = "podMetadata"    // Pod 模板的标签与注解（重启注解除外）
	PartContainers     = "containers"     // 增减容器、拉镜像策略
)

// templatePartSignatures Pod 模板各类设置的签名（不含 envFrom：它要两份都带时才比，见 envFromSeen）
func templatePartSignatures(tpl cluster.PodTemplate) map[string]string {
	type perContainer struct {
		Probes   []*cluster.Probe
		Mounts   []cluster.VolumeMount
		Command  [][]string
		Ports    []cluster.ContainerPort
		NamePull []string
	}
	var pc perContainer
	for _, c := range tpl.Containers {
		pc.Probes = append(pc.Probes, c.LivenessProbe, c.ReadinessProbe, c.StartupProbe)
		pc.Mounts = append(pc.Mounts, c.VolumeMounts...)
		pc.Command = append(pc.Command, c.Command, c.Args, []string{c.WorkingDir})
		pc.Ports = append(pc.Ports, c.Ports...)
		pc.NamePull = append(pc.NamePull, c.Name+"|"+c.ImagePullPolicy)
	}
	meta := withoutRestartAnnotation(tpl)
	return map[string]string{
		PartProbes: signature(pc.Probes),
		PartVolumes: signature(struct {
			Volumes []cluster.VolumeSpec
			Mounts  []cluster.VolumeMount
		}{tpl.Volumes, pc.Mounts}),
		PartCommand: signature(pc.Command),
		PartPorts:   signature(pc.Ports),
		PartScheduling: signature(struct {
			NodeSelector map[string]string
			Tolerations  []cluster.Toleration
			Affinity     *cluster.Affinity
			Runtime      string
			HostNetwork  bool
			DNSPolicy    string
		}{tpl.NodeSelector, tpl.Tolerations, tpl.Affinity, tpl.RuntimeClassName, tpl.HostNetwork, tpl.DNSPolicy}),
		PartServiceAccount: signature([]any{tpl.ServiceAccountName, tpl.ImagePullSecrets}),
		PartPodMetadata:    signature([]any{meta.Labels, meta.Annotations}),
		PartContainers:     signature(pc.NamePull),
	}
}

// withoutRestartAnnotation 去掉重启注解的模板（不改传进来的）
func withoutRestartAnnotation(tpl cluster.PodTemplate) cluster.PodTemplate {
	if _, ok := tpl.Annotations[restartedAtAnnotation]; !ok {
		return tpl
	}
	var ann map[string]string // 只有重启注解时为 nil：与本来就没有注解的模板签名相同
	for k, v := range tpl.Annotations {
		if k != restartedAtAnnotation {
			if ann == nil {
				ann = map[string]string{}
			}
			ann[k] = v
		}
	}
	tpl.Annotations = ann
	return tpl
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
