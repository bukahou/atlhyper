// Package cluster 定义 K8s 集群资源数据模型
//
// 包含所有 K8s 资源类型、集群快照、概览。
// Agent ↔ Master 通信的核心数据结构。
package cluster

// ============================================================
// 集群域内共用类型
// ============================================================

// LabelSelector 标签选择器
type LabelSelector struct {
	MatchLabels      map[string]string `json:"matchLabels,omitempty"`
	MatchExpressions []LabelExpr       `json:"matchExpressions,omitempty"`
}

// LabelExpr 标签表达式
type LabelExpr struct {
	Key      string   `json:"key"`
	Operator string   `json:"operator"`
	Values   []string `json:"values,omitempty"`
}

// Toleration 容忍
type Toleration struct {
	Key               string `json:"key,omitempty"`
	Operator          string `json:"operator,omitempty"`
	Value             string `json:"value,omitempty"`
	Effect            string `json:"effect,omitempty"`
	TolerationSeconds *int64 `json:"tolerationSeconds,omitempty"`
}

// Affinity 亲和性（简化版）
type Affinity struct {
	NodeAffinity    string `json:"nodeAffinity,omitempty"`
	PodAffinity     string `json:"podAffinity,omitempty"`
	PodAntiAffinity string `json:"podAntiAffinity,omitempty"`
}

// WorkloadCondition 工作负载状态条件（通用）
type WorkloadCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
	LastUpdateTime     string `json:"lastUpdateTime,omitempty"`
	LastTransitionTime string `json:"lastTransitionTime,omitempty"`
}

// WorkloadRollout 工作负载发布状态
type WorkloadRollout struct {
	Phase   string   `json:"phase"`
	Message string   `json:"message,omitempty"`
	Badges  []string `json:"badges,omitempty"`
}

// ============================================================
// Pod 模板及容器（Deployment/StatefulSet/DaemonSet/Job 共用）
// ============================================================

// PodTemplate Pod 模板
type PodTemplate struct {
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Containers  []ContainerDetail `json:"containers"`
	// Sidecars 写成初始化容器、但一直跑到 Pod 结束的（restartPolicy: Always）：和主容器一样占资源。不混进 Containers：
	// 改镜像、改资源、发布的版本都只认主容器。没有时是空数组；nil = 旧版 Agent 不带，有没有不知道
	Sidecars           []ContainerDetail `json:"sidecars"`
	Volumes            []VolumeSpec      `json:"volumes,omitempty"`
	ServiceAccountName string            `json:"serviceAccountName,omitempty"`
	NodeSelector       map[string]string `json:"nodeSelector,omitempty"`
	Tolerations        []Toleration      `json:"tolerations,omitempty"`
	Affinity           *Affinity         `json:"affinity,omitempty"`
	RuntimeClassName   string            `json:"runtimeClassName,omitempty"`
	ImagePullSecrets   []string          `json:"imagePullSecrets,omitempty"`
	HostNetwork        bool              `json:"hostNetwork,omitempty"`
	DNSPolicy          string            `json:"dnsPolicy,omitempty"`
}

// LongRunning 一直在跑的容器：主容器在前、sidecar 在后（占资源的是它们全部）
func (t *PodTemplate) LongRunning() []ContainerDetail {
	return append(append(make([]ContainerDetail, 0, len(t.Containers)+len(t.Sidecars)), t.Containers...), t.Sidecars...)
}

// ContainerDetail 容器详情
type ContainerDetail struct {
	Name            string          `json:"name"`
	Image           string          `json:"image"`
	ImagePullPolicy string          `json:"imagePullPolicy,omitempty"`
	Ports           []ContainerPort `json:"ports,omitempty"`
	Envs            []EnvVar        `json:"envs,omitempty"`
	// EnvFrom 整份引用的 ConfigMap / Secret（只有名字与前缀；键在快照的 ConfigMap / Secret 里）
	EnvFrom        []EnvFromSource   `json:"envFrom,omitempty"`
	VolumeMounts   []VolumeMount     `json:"volumeMounts,omitempty"`
	Requests       map[string]string `json:"requests,omitempty"`
	Limits         map[string]string `json:"limits,omitempty"`
	LivenessProbe  *Probe            `json:"livenessProbe,omitempty"`
	ReadinessProbe *Probe            `json:"readinessProbe,omitempty"`
	StartupProbe   *Probe            `json:"startupProbe,omitempty"`
	Command        []string          `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	WorkingDir     string            `json:"workingDir,omitempty"`
}

// EnvFromSource 用 envFrom 整份引用的一个 ConfigMap 或 Secret：它的每个键（加上前缀）成为一个环境变量
type EnvFromSource struct {
	Kind   string `json:"kind"` // EnvFromConfigMap / EnvFromSecret
	Name   string `json:"name"`
	Prefix string `json:"prefix,omitempty"`
}

// EnvFromSource.Kind 的取值
const (
	EnvFromConfigMap = "configmap"
	EnvFromSecret    = "secret"
)

// ContainerPort 容器端口
type ContainerPort struct {
	Name          string `json:"name,omitempty"`
	ContainerPort int32  `json:"containerPort"`
	Protocol      string `json:"protocol,omitempty"`
	HostPort      int32  `json:"hostPort,omitempty"`
}

// EnvVar 环境变量
type EnvVar struct {
	Name      string `json:"name"`
	Value     string `json:"value,omitempty"`
	ValueFrom string `json:"valueFrom,omitempty"`
	// Withheld 写着的是 AtlHyper 自己的凭据：值已经去掉，谁都不给看（见 own_secret.go）
	Withheld bool `json:"withheld,omitempty"`
}

// VolumeMount 卷挂载
type VolumeMount struct {
	Name      string `json:"name"`
	MountPath string `json:"mountPath"`
	SubPath   string `json:"subPath,omitempty"`
	ReadOnly  bool   `json:"readOnly,omitempty"`
}

// VolumeSpec 卷定义
type VolumeSpec struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Source string `json:"source,omitempty"`
	// Secrets 不是 Secret 卷、但也引用着 Secret 的（Projected、CSI 等）引用了哪几个；旧版 Agent 不带
	Secrets []string `json:"secrets,omitempty"`
}

// VolumeTypeSecret Secret 卷（VolumeSpec.Type）：Source 是它的名字
const VolumeTypeSecret = "Secret"

// Probe 探针
type Probe struct {
	Type string `json:"type"`
	Path string `json:"path,omitempty"`
	Port int32  `json:"port,omitempty"`
	// Scheme httpGet 的协议（HTTP / HTTPS；K8s 默认 HTTP）；旧版 Agent 不带
	Scheme string `json:"scheme,omitempty"`
	// Host 探的是别的地址（httpGet.host / tcpSocket.host，一般不写 = Pod 自己）；旧版 Agent 不带
	Host string `json:"host,omitempty"`
	// PortName 端口写的是名字时的那个名字（Port 是按容器声明的端口换出来的，换不出为 0）；旧版 Agent 不带
	PortName            string `json:"portName,omitempty"`
	Command             string `json:"command,omitempty"`
	InitialDelaySeconds int32  `json:"initialDelaySeconds,omitempty"`
	PeriodSeconds       int32  `json:"periodSeconds,omitempty"`
	TimeoutSeconds      int32  `json:"timeoutSeconds,omitempty"`
	SuccessThreshold    int32  `json:"successThreshold,omitempty"`
	FailureThreshold    int32  `json:"failureThreshold,omitempty"`
}
