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

type NamespaceResources struct {
	Pods            int `json:"pods"`
	PodsRunning     int `json:"podsRunning"`
	PodsPending     int `json:"podsPending"`
	PodsFailed      int `json:"podsFailed"`
	PodsSucceeded   int `json:"podsSucceeded"`
	Deployments     int `json:"deployments"`
	StatefulSets    int `json:"statefulSets"`
	DaemonSets      int `json:"daemonSets"`
	ReplicaSets     int `json:"replicaSets"`
	Jobs            int `json:"jobs"`
	CronJobs        int `json:"cronJobs"`
	Services        int `json:"services"`
	Ingresses       int `json:"ingresses"`
	NetworkPolicies int `json:"networkPolicies"`
	ConfigMaps      int `json:"configMaps"`
	Secrets         int `json:"secrets"`
	ServiceAccounts int `json:"serviceAccounts"`
	PVCs            int `json:"pvcs"`
}

func (n *Namespace) GetName() string     { return n.Summary.Name }
func (n *Namespace) IsActive() bool      { return n.Status.Phase == "Active" }
func (n *Namespace) IsTerminating() bool { return n.Status.Phase == "Terminating" }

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

func (c *ConfigMap) KeyCount() int { return len(c.DataKeys) }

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

func (s *Secret) KeyCount() int              { return len(s.DataKeys) }
func (s *Secret) IsTLSSecret() bool          { return s.Type == "kubernetes.io/tls" }
func (s *Secret) IsDockerConfigSecret() bool { return s.Type == "kubernetes.io/dockerconfigjson" }
