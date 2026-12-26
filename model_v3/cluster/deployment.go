package cluster

import (
	"math"
	"time"

	model_v3 "AtlHyper/model_v3"
)

// Deployment K8s Deployment 资源模型
type Deployment struct {
	Summary     DeploymentSummary  `json:"summary"`
	Spec        DeploymentSpec     `json:"spec"`
	Template    PodTemplate        `json:"template"`
	Status      DeploymentStatus   `json:"status"`
	Rollout     *DeploymentRollout `json:"rollout,omitempty"`
	ReplicaSets []ReplicaSetBrief  `json:"replicaSets,omitempty"`
	Annotations map[string]string  `json:"annotations,omitempty"`
	Labels      map[string]string  `json:"labels,omitempty"`
	// FieldManagers 谁最近改过它（Master 判变更的来源用）；旧版 Agent 不报
	FieldManagers []FieldManager `json:"fieldManagers,omitempty"`
}

// DeploymentSummary 摘要信息
type DeploymentSummary struct {
	// UID 对象的 UID（同名删掉重建后不同）；旧版 Agent 不报，为空串
	UID string `json:"uid,omitempty"`
	// Generation 对象的 metadata.generation（设定变化时加一）；旧版 Agent 不报，为 0
	Generation  int64     `json:"generation,omitempty"`
	Name        string    `json:"name"`
	Namespace   string    `json:"namespace"`
	Strategy    string    `json:"strategy"`
	Replicas    int32     `json:"replicas"`
	Updated     int32     `json:"updated"`
	Ready       int32     `json:"ready"`
	Available   int32     `json:"available"`
	Unavailable int32     `json:"unavailable,omitempty"`
	Paused      bool      `json:"paused,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	Age         string    `json:"age"`
	Selector    string    `json:"selector,omitempty"`
}

// DeploymentSpec 规格
type DeploymentSpec struct {
	Replicas                *int32              `json:"replicas,omitempty"`
	Selector                *LabelSelector      `json:"selector,omitempty"`
	Strategy                *DeploymentStrategy `json:"strategy,omitempty"`
	MinReadySeconds         int32               `json:"minReadySeconds,omitempty"`
	RevisionHistoryLimit    *int32              `json:"revisionHistoryLimit,omitempty"`
	ProgressDeadlineSeconds *int32              `json:"progressDeadlineSeconds,omitempty"`
}

// DeploymentStrategy 更新策略
type DeploymentStrategy struct {
	Type          string                 `json:"type"`
	RollingUpdate *RollingUpdateStrategy `json:"rollingUpdate,omitempty"`
}

// RollingUpdateStrategy 滚动更新策略
type RollingUpdateStrategy struct {
	MaxUnavailable string `json:"maxUnavailable,omitempty"`
	MaxSurge       string `json:"maxSurge,omitempty"`
}

// DeploymentStatus 状态
type DeploymentStatus struct {
	ObservedGeneration  int64                 `json:"observedGeneration,omitempty"`
	Replicas            int32                 `json:"replicas"`
	UpdatedReplicas     int32                 `json:"updatedReplicas,omitempty"`
	ReadyReplicas       int32                 `json:"readyReplicas,omitempty"`
	AvailableReplicas   int32                 `json:"availableReplicas,omitempty"`
	UnavailableReplicas int32                 `json:"unavailableReplicas,omitempty"`
	CollisionCount      *int32                `json:"collisionCount,omitempty"`
	Conditions          []DeploymentCondition `json:"conditions,omitempty"`
}

// DeploymentCondition 状态条件
type DeploymentCondition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason,omitempty"`
	Message            string    `json:"message,omitempty"`
	LastUpdateTime     time.Time `json:"lastUpdateTime,omitempty"`
	LastTransitionTime time.Time `json:"lastTransitionTime,omitempty"`
}

// DeploymentRollout 滚动更新状态
type DeploymentRollout struct {
	Phase   string   `json:"phase"`
	Message string   `json:"message,omitempty"`
	Badges  []string `json:"badges,omitempty"`
}

// ReplicaSetBrief ReplicaSet 简要信息
type ReplicaSetBrief struct {
	Name      string    `json:"name"`
	Namespace string    `json:"namespace"`
	Revision  string    `json:"revision,omitempty"`
	Replicas  int32     `json:"replicas"`
	Ready     int32     `json:"ready"`
	Available int32     `json:"available"`
	Image     string    `json:"image,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Age       string    `json:"age"`
}

// ReplicaSet K8s ReplicaSet 完整模型
type ReplicaSet struct {
	model_v3.CommonMeta
	Replicas          int32             `json:"replicas"`
	ReadyReplicas     int32             `json:"readyReplicas"`
	AvailableReplicas int32             `json:"availableReplicas"`
	Selector          map[string]string `json:"selector,omitempty"`
	// Revision Deployment 的版本号（deployment.kubernetes.io/revision 注解）；不是 Deployment 的或旧版 Agent 为空
	Revision string `json:"revision,omitempty"`
	// Image 模板里第一个容器的镜像
	Image string `json:"image,omitempty"`
	// SidecarImages 模板里各 sidecar 的镜像（容器名 → 镜像）；没有 sidecar 的不带
	SidecarImages map[string]string `json:"sidecarImages,omitempty"`
}

func (d *Deployment) GetName() string      { return d.Summary.Name }
func (d *Deployment) GetNamespace() string { return d.Summary.Namespace }
func (d *Deployment) IsHealthy() bool {
	return d.Summary.Ready == d.Summary.Replicas && d.Summary.Replicas > 0
}
func (d *Deployment) IsUpdating() bool { return d.Summary.Updated < d.Summary.Replicas }
func (d *Deployment) IsPaused() bool   { return d.Summary.Paused }

// DefaultProgressDeadline 发布的期限没写时 K8s 的默认值；StatefulSet / DaemonSet 没有这一项，用同一个
const DefaultProgressDeadline = 10 * time.Minute

// ProgressDeadline 新 Pod 多久还没就绪算发布没有进展：spec.progressDeadlineSeconds；没写、或写成不设期限（int32 最大值）时按默认值
func (d *Deployment) ProgressDeadline() time.Duration {
	if s := d.Spec.ProgressDeadlineSeconds; s != nil && *s > 0 && *s != math.MaxInt32 {
		return time.Duration(*s) * time.Second
	}
	return DefaultProgressDeadline
}
