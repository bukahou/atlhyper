package model

import "errors"

// 入口路径：一个对外域名从外面进来经过哪些组件。
// 网关这一段（路由对象、路由挂的网关、网关背后的工作负载）从快照里的 K8s 对象关系推；
// 网关之前的（隧道、外部负载均衡的集群内代理等）推不出来，在集群设置里按集群声明一张清单。

// EntryComponentKinds 能声明的工作负载种类（唯一一份：校验、设置页的可选项都从这里来）
var EntryComponentKinds = []string{"Deployment", "DaemonSet", "StatefulSet"}

const (
	EntryComponentMax     = 20  // 每个集群至多声明几项
	EntryComponentNoteMax = 200 // 说明至多几个字（按字符数）
)

// 调用方按类型判断（⛔ 不比较文案）
var (
	ErrEntryComponentNotFound = errors.New("没有这一项")
)

// WorkloadRef 一个工作负载
type WorkloadRef struct {
	Namespace string `json:"namespace"`
	Kind      string `json:"kind"` // Deployment / DaemonSet / StatefulSet
	Name      string `json:"name"`
}

// EntryComponentView 声明的一项
type EntryComponentView struct {
	ID        int64  `json:"id"`
	Namespace string `json:"namespace"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Note      string `json:"note"`
	CreatedBy string `json:"createdBy"`
	CreatedAt string `json:"createdAt"` // RFC 3339（UTC）
}

// EntryComponentInput 声明一项（namespace、kind、name 必填；note 可空）
type EntryComponentInput struct {
	Namespace *string `json:"namespace"`
	Kind      *string `json:"kind"`
	Name      *string `json:"name"`
	Note      string  `json:"note"`
}

// EntryGateway 从路由对象推出的一个网关（Gateway API）
type EntryGateway struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// ClassName 网关的类；快照里没有这个 Gateway 对象（没有读权限或已删除）时为空串
	ClassName string `json:"className"`
	// Routes 挂在它上面的 HTTPRoute（namespace/name，排序）
	Routes []string `json:"routes"`
	// Hosts 这些路由的域名（排序、去重）
	Hosts []string `json:"hosts"`
	// Workload 网关背后的工作负载：带 Gateway API 标签的 Service 按选择器选中的 Pod 同属的那一个；推不出为 null
	Workload *WorkloadRef `json:"workload"`
	// WorkloadUnknown 推不出的原因（cluster.GatewayWorkload*：no_service / no_selector / no_pods）；推出来了为空串
	WorkloadUnknown string `json:"workloadUnknown"`
}

// EntryIngress 原生 Ingress（没有网关对象；入口控制器是谁从对象关系里看不出）
type EntryIngress struct {
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	ClassName string   `json:"className"`
	Hosts     []string `json:"hosts"`
}

// EntryPathDerived 从快照里的对象关系推出来的那一段（只读）
type EntryPathDerived struct {
	// HasSnapshot 有没有这个集群的快照；没有时下面都为空
	HasSnapshot bool `json:"hasSnapshot"`
	// GatewaysNotCollected Agent 没有读 Gateway 的权限：网关只有路由里写的名字，没有类
	GatewaysNotCollected bool           `json:"gatewaysNotCollected"`
	Gateways             []EntryGateway `json:"gateways"`
	Ingresses            []EntryIngress `json:"ingresses"`
}

// EntryPathOptions 设置页的可选项与上限（后端给，前端不另写）
type EntryPathOptions struct {
	Kinds         []string `json:"kinds"`
	MaxItems      int      `json:"maxItems"`
	NoteMaxLength int      `json:"noteMaxLength"`
}

// EntryPathView 设置 → 集群 → 入口路径
type EntryPathView struct {
	ClusterID string               `json:"clusterId"`
	Derived   EntryPathDerived     `json:"derived"`
	Declared  []EntryComponentView `json:"declared"`
	// Candidates 加的时候可选的工作负载（快照里的 Deployment / DaemonSet / StatefulSet，已声明的不列；按命名空间、种类、名字排）
	Candidates []WorkloadRef    `json:"candidates"`
	Options    EntryPathOptions `json:"options"`
}
