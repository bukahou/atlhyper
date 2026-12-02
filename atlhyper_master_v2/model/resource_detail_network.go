// atlhyper_master_v2/model/resource_detail_network.go
// 资源抽屉：网络与存储几类的详情（GET /api/v2/{kind}/detail）
package model

// DetailServicePort Service 的一个端口：port → targetPort / protocol，NodePort 类型另有 nodePort
type DetailServicePort struct {
	Name       string `json:"name"`
	Port       int32  `json:"port"`
	TargetPort string `json:"targetPort"`
	Protocol   string `json:"protocol"`
	NodePort   int32  `json:"nodePort"`
}

// DetailBackend Service 后面的一个 Pod
type DetailBackend struct {
	Pod     string `json:"pod"`
	Address string `json:"address"`
	Node    string `json:"node"`
	Ready   bool   `json:"ready"`
}

// K8sServiceDetail Service 抽屉（K8s 对象；「服务详情」页是另一个视图 ServiceDetailView）
type K8sServiceDetail struct {
	Name      string     `json:"name"`
	Namespace string     `json:"namespace"`
	Status    ViewStatus `json:"status"` // 同清单：ready / partial / no_ready / no_pods / no_selector / unknown
	// Type ClusterIP / NodePort / LoadBalancer / ExternalName（K8s 原值，前端按语言文件写成话）
	Type                string              `json:"type"`
	ClusterIP           string              `json:"clusterIP"`
	ExternalIPs         []string            `json:"externalIPs"`
	LoadBalancerIngress []string            `json:"loadBalancerIngress"`
	ExternalName        string              `json:"externalName"`
	Ports               []DetailServicePort `json:"ports"`
	Selector            string              `json:"selector"`
	SessionAffinity     string              `json:"sessionAffinity"`
	CreatedAt           string              `json:"createdAt"`
	Backends            []DetailBackend     `json:"backends"` // 就绪的在前
}

// DetailIngressRule Ingress 的一条规则（域名 + 路径 → Service:端口）
type DetailIngressRule struct {
	Host     string     `json:"host"` // 没写域名为 *
	Path     string     `json:"path"`
	PathType string     `json:"pathType"`
	Service  string     `json:"service"`
	Port     string     `json:"port"`
	Status   ViewStatus `json:"status"` // 同清单每一行：ready / backend_partial / backend_down / backend_missing / unknown
}

// DetailIngressTLS 一组证书
type DetailIngressTLS struct {
	Hosts  []string `json:"hosts"`
	Secret string   `json:"secret"`
}

// IngressDetail Ingress 抽屉
type IngressDetail struct {
	Name         string              `json:"name"`
	Namespace    string              `json:"namespace"`
	Status       ViewStatus          `json:"status"` // 各条规则里最差的那个
	IngressClass string              `json:"ingressClass"`
	Rules        []DetailIngressRule `json:"rules"`
	TLS          []DetailIngressTLS  `json:"tls"`
	LoadBalancer []string            `json:"loadBalancer"`
	CreatedAt    string              `json:"createdAt"`
}

// DetailPolicyPeer 网络策略的一个对端：type 为 pods（同命名空间按标签）/ namespaces（按命名空间标签）/ ip_block / all
type DetailPolicyPeer struct {
	Type     string   `json:"type"`
	Selector string   `json:"selector"` // a=b,c=d；空串 = 全部
	CIDR     string   `json:"cidr"`
	Except   []string `json:"except"`
}

// DetailPolicyRule 一条规则：这些对端、这些端口（端口为空 = 全部端口）
type DetailPolicyRule struct {
	Peers []DetailPolicyPeer `json:"peers"` // 为空 = 任何来源 / 去向
	Ports []string           `json:"ports"` // 5432/TCP
}

// NetworkPolicyDetail NetworkPolicy 抽屉
type NetworkPolicyDetail struct {
	Name        string `json:"name"`
	Namespace   string `json:"namespace"`
	PodSelector string `json:"podSelector"` // 空串 = 命名空间里全部 Pod
	// Ingress / Egress 这个方向管不管：not_managed（不管）/ deny_all（管了但一条规则都没有 = 全拒绝）/ listed（只放行列出的）
	Ingress      string             `json:"ingress"`
	Egress       string             `json:"egress"`
	IngressRules []DetailPolicyRule `json:"ingressRules"`
	EgressRules  []DetailPolicyRule `json:"egressRules"`
	CreatedAt    string             `json:"createdAt"`
}

// PVDetail PersistentVolume 抽屉
type PVDetail struct {
	Name          string      `json:"name"`
	Status        ViewStatus  `json:"status"` // 同清单
	Capacity      string      `json:"capacity"`
	AccessModes   []string    `json:"accessModes"`
	ReclaimPolicy string      `json:"reclaimPolicy"`
	StorageClass  string      `json:"storageClass"`
	Source        string      `json:"source"` // 卷的来源类型（K8s 原值，如 local、nfs、csi）
	Claim         *DetailRef  `json:"claim"`  // 绑定到哪个申领；没有为 null
	UsedBy        []DetailRef `json:"usedBy"` // 挂着它的 Pod（经申领）
	CreatedAt     string      `json:"createdAt"`
}

// PVCDetail PersistentVolumeClaim 抽屉
type PVCDetail struct {
	Name         string      `json:"name"`
	Namespace    string      `json:"namespace"`
	Status       ViewStatus  `json:"status"` // 同清单
	Requested    string      `json:"requested"`
	Actual       string      `json:"actual"`
	StorageClass string      `json:"storageClass"`
	AccessModes  []string    `json:"accessModes"`
	VolumeMode   string      `json:"volumeMode"`
	Volume       *DetailRef  `json:"volume"` // 绑定的卷；没有为 null
	UsedBy       []DetailRef `json:"usedBy"` // 挂着它的 Pod
	CreatedAt    string      `json:"createdAt"`
}
