package cluster

import "time"

// Pod K8s Pod 资源模型
type Pod struct {
	Summary        PodSummary           `json:"summary"`
	Spec           PodSpec              `json:"spec"`
	Status         PodStatus            `json:"status"`
	Containers     []PodContainerDetail `json:"containers"`
	InitContainers []PodContainerDetail `json:"initContainers,omitempty"`
	Volumes        []VolumeSpec         `json:"volumes,omitempty"`
	Labels         map[string]string    `json:"labels,omitempty"`
	Annotations    map[string]string    `json:"annotations,omitempty"`
}

// PodSummary Pod 摘要信息
type PodSummary struct {
	Name      string    `json:"name"`
	Namespace string    `json:"namespace"`
	NodeName  string    `json:"nodeName,omitempty"`
	OwnerKind string    `json:"ownerKind,omitempty"`
	OwnerName string    `json:"ownerName,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Age       string    `json:"age"`
	// DeletionTimestamp metadata.deletionTimestamp：Pod 正在被删除时才有（旧 Agent 不带）。
	// K8s 写的是宽限期到期的时刻（发起删除 + 宽限秒数），不是发起删除的时刻；要用时经 Pod.Deletion
	DeletionTimestamp *time.Time `json:"deletionTimestamp,omitempty"`
	// DeletionGracePeriodSeconds metadata.deletionGracePeriodSeconds：这次删除给的宽限秒数
	DeletionGracePeriodSeconds *int64 `json:"deletionGracePeriodSeconds,omitempty"`
}

// PodSpec Pod 规格
type PodSpec struct {
	RestartPolicy                 string            `json:"restartPolicy,omitempty"`
	ServiceAccountName            string            `json:"serviceAccountName,omitempty"`
	NodeSelector                  map[string]string `json:"nodeSelector,omitempty"`
	Tolerations                   []Toleration      `json:"tolerations,omitempty"`
	Affinity                      *Affinity         `json:"affinity,omitempty"`
	DNSPolicy                     string            `json:"dnsPolicy,omitempty"`
	HostNetwork                   bool              `json:"hostNetwork,omitempty"`
	RuntimeClassName              string            `json:"runtimeClassName,omitempty"`
	PriorityClassName             string            `json:"priorityClassName,omitempty"`
	TerminationGracePeriodSeconds *int64            `json:"terminationGracePeriodSeconds,omitempty"`
	ImagePullSecrets              []string          `json:"imagePullSecrets,omitempty"`
}

// PodStatus Pod 状态
type PodStatus struct {
	Phase    string   `json:"phase"`
	Ready    string   `json:"ready"`
	Restarts int32    `json:"restarts"`
	QoSClass string   `json:"qosClass,omitempty"`
	PodIP    string   `json:"podIP,omitempty"`
	PodIPs   []string `json:"podIPs,omitempty"`
	HostIP   string   `json:"hostIP,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Message  string   `json:"message,omitempty"`
	// StarvedResource 被节点赶走（Reason = PodReasonEvicted）是因为节点缺哪样：memory / ephemeral-storage / inodes / pids（kubelet 自己的叫法）；
	// 不是因为节点缺（自己超过了上限）、认不出、旧版 Agent 时为空
	StarvedResource string         `json:"starvedResource,omitempty"`
	Conditions      []PodCondition `json:"conditions,omitempty"`
	CPUUsage        string         `json:"cpuUsage,omitempty"`
	MemoryUsage     string         `json:"memoryUsage,omitempty"`
}

// PodReasonEvicted 被节点赶走的 Pod 的原因（K8s 写在 Pod 自己身上的）：对象会一直留着，阶段是 Failed
const PodReasonEvicted = "Evicted"

// IsEvicted 是不是被节点赶走后留下的
func (p *Pod) IsEvicted() bool { return p.IsFailed() && p.Status.Reason == PodReasonEvicted }

// PodCondition Pod 状态条件
type PodCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
	LastTransitionTime string `json:"lastTransitionTime,omitempty"`
}

// PodContainerDetail Pod 容器详情（合并 spec + status）
type PodContainerDetail struct {
	Name string `json:"name"`
	// Sidecar 写成初始化容器、但一直跑到 Pod 结束的（见 PodTemplate.Sidecars）；旧版 Agent 不带
	Sidecar bool `json:"sidecar,omitempty"`
	// Image 运行中的镜像（容器状态里的；还没有状态时为 spec 写的）
	Image string `json:"image"`
	// SpecImage Pod spec 里写的镜像；ImageID 运行中的镜像 ID（容器状态的 imageID）。旧版 Agent 不带
	SpecImage       string          `json:"specImage,omitempty"`
	ImageID         string          `json:"imageId,omitempty"`
	ImagePullPolicy string          `json:"imagePullPolicy,omitempty"`
	Command         []string        `json:"command,omitempty"`
	Args            []string        `json:"args,omitempty"`
	WorkingDir      string          `json:"workingDir,omitempty"`
	Ports           []ContainerPort `json:"ports,omitempty"`
	Envs            []EnvVar        `json:"envs,omitempty"`
	// EnvFrom 整份引用的 ConfigMap / Secret（见 ContainerDetail.EnvFrom）；旧版 Agent 不带
	EnvFrom      []EnvFromSource   `json:"envFrom,omitempty"`
	VolumeMounts []VolumeMount     `json:"volumeMounts,omitempty"`
	Requests     map[string]string `json:"requests,omitempty"`
	Limits       map[string]string `json:"limits,omitempty"`
	// MemoryUsage 这个容器用着的内存（K8s 的写法）。只有一个容器的 Pod 不带：就是 Pod 的 Status.MemoryUsage；旧版 Agent 不带
	MemoryUsage    string `json:"memoryUsage,omitempty"`
	LivenessProbe  *Probe `json:"livenessProbe,omitempty"`
	ReadinessProbe *Probe `json:"readinessProbe,omitempty"`
	StartupProbe   *Probe `json:"startupProbe,omitempty"`

	State                  string `json:"state"`
	StateReason            string `json:"stateReason,omitempty"`
	StateMessage           string `json:"stateMessage,omitempty"`
	Ready                  bool   `json:"ready"`
	RestartCount           int32  `json:"restartCount"`
	LastTerminationReason  string `json:"lastTerminationReason,omitempty"`
	LastTerminationMessage string `json:"lastTerminationMessage,omitempty"`
	LastTerminationTime    string `json:"lastTerminationTime,omitempty"`
	// LastTerminationExitCode 上一次结束的退出码；没有上一次结束的记录、或旧版 Agent 不带时为 nil（不知道，不是 0）
	LastTerminationExitCode *int32 `json:"lastTerminationExitCode,omitempty"`
}

func (p *Pod) GetName() string      { return p.Summary.Name }
func (p *Pod) GetNamespace() string { return p.Summary.Namespace }
func (p *Pod) GetNodeName() string  { return p.Summary.NodeName }
func (p *Pod) IsRunning() bool      { return p.Status.Phase == "Running" }
func (p *Pod) IsPending() bool      { return p.Status.Phase == "Pending" }
func (p *Pod) IsFailed() bool       { return p.Status.Phase == "Failed" }
func (p *Pod) IsSucceeded() bool    { return p.Status.Phase == "Succeeded" }
func (p *Pod) HasRestarts() bool    { return p.Status.Restarts > 0 }

// IsFinished 已结束（Succeeded / Failed）：不再占节点资源，节点的 Pod 数不算它
func (p *Pod) IsFinished() bool { return p.IsSucceeded() || p.IsFailed() }

func (p *Pod) IsReady() bool {
	for _, c := range p.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

// NotReadySince Pod 没就绪时，就绪条件最近一次变成 False 的时刻（从没就绪过的是它建出来的时候）；就绪着、或时刻读不到时 ok = false
func (p *Pod) NotReadySince() (time.Time, bool) {
	if p.IsReady() {
		return time.Time{}, false
	}
	for _, c := range p.Status.Conditions {
		if c.Type != "Ready" || c.Status == "True" {
			continue
		}
		at, err := time.Parse(time.RFC3339, c.LastTransitionTime)
		return at, err == nil && !at.IsZero() && at.Year() > 1
	}
	return time.Time{}, false
}

// ReadySince Pod 就绪时，就绪条件最近一次变成 True 的时刻（之后一直就绪）；没就绪、或时刻读不到（含零值）时 ok = false
func (p *Pod) ReadySince() (time.Time, bool) {
	for _, c := range p.Status.Conditions {
		if c.Type != "Ready" {
			continue
		}
		if c.Status != "True" {
			return time.Time{}, false
		}
		at, err := time.Parse(time.RFC3339, c.LastTransitionTime)
		if err != nil || at.IsZero() {
			return time.Time{}, false
		}
		return at, true
	}
	return time.Time{}, false
}

// ConfiguredImage Pod spec 里写的镜像（与工作负载模板比的就是它）；旧版 Agent 不带 SpecImage 时退回 Image
func (c *PodContainerDetail) ConfiguredImage() string {
	if c.SpecImage != "" {
		return c.SpecImage
	}
	return c.Image
}
