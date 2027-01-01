package cluster

import model_v3 "AtlHyper/model_v3"

// Namespace K8s Namespace 资源模型
type Namespace struct {
	Summary     NamespaceSummary   `json:"summary"`
	Status      NamespaceStatus    `json:"status"`
	Resources   NamespaceResources `json:"resources"`
	Quotas      []ResourceQuota    `json:"quotas,omitempty"`
	LimitRanges []LimitRange       `json:"limitRanges,omitempty"`
	Labels      map[string]string  `json:"labels,omitempty"`
	Annotations map[string]string  `json:"annotations,omitempty"`
}

type NamespaceSummary struct {
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
	Age       string `json:"age"`
}

type NamespaceStatus struct {
	Phase string `json:"phase"`
}

// NamespaceResources 命名空间里有多少东西：只数 Pod，别的清单主控手里有，要用时自己数
type NamespaceResources struct {
	Pods int `json:"pods"`
}

func (n *Namespace) GetName() string { return n.Summary.Name }

// ConfigMap K8s ConfigMap（只存 Key，不存 Value）
type ConfigMap struct {
	model_v3.CommonMeta
	// DataKeys 全部的键（data 与 binaryData），不传值
	DataKeys []string `json:"dataKeys,omitempty"`
	// BinaryKeys 其中二进制（binaryData）的键；KeySizes 每个键的值有多少字节（不传内容）。旧版 Agent 不报
	BinaryKeys []string         `json:"binaryKeys,omitempty"`
	KeySizes   map[string]int64 `json:"keySizes,omitempty"`
	// ResourceVersion 内容或元数据改过就会变（Master 据此发现「改了配置」，不传内容）
	ResourceVersion string `json:"resourceVersion,omitempty"`
	// FieldManagers 谁最近改过它（Master 判变更的来源用）；旧版 Agent 不报
	FieldManagers []FieldManager `json:"fieldManagers,omitempty"`
}

// Secret K8s Secret（只存 Key 和类型，不存 Value）
type Secret struct {
	model_v3.CommonMeta
	Type     string   `json:"type"`
	DataKeys []string `json:"dataKeys,omitempty"`
	// ResourceVersion 内容或元数据改过就会变（Master 据此发现「改了配置」，不传内容）
	ResourceVersion string `json:"resourceVersion,omitempty"`
	// FieldManagers 谁最近改过它（Master 判变更的来源用）；旧版 Agent 不报
	FieldManagers []FieldManager `json:"fieldManagers,omitempty"`
}
