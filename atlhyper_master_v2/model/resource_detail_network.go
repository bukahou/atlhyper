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
	// BackendsCollection 后面的 Pod 那一节这一轮采没采到：来自 EndpointSlice 时看 Service 那一类，按选择器从 Pod 找时看 Pod 那一类
	BackendsCollection ListCollection `json:"backendsCollection"`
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

// TLS 里一个域名证书的状态
const (
	IngressCertOK          = "ok"           // 从外面看到的证书离到期还远（或在续期）
	IngressCertExpiring    = "expiring"     // 剩不到 ProbeCertWarnDays 天且没有续期迹象（与探测页同一个判断）
	IngressCertNone        = "none"         // 探测里没有这个域名的证书
	IngressCertQueryFailed = "query_failed" // 探测结果没取到
)

// IngressCert TLS 里一个域名的证书：外部探测从外面看到的那张（经 CDN 时是 CDN 的证书，不一定是 TLS Secret 里的）
type IngressCert struct {
	Host     string `json:"host"`
	State    string `json:"state"`
	NotAfter string `json:"notAfter"` // RFC 3339；没有时为空串
	DaysLeft *int   `json:"daysLeft"` // 没有时为 null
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
	// Certs TLS 里每个域名的证书（去重、去通配，按出现顺序）
	Certs []IngressCert `json:"certs"`
	// SLOHosts 规则与 TLS 里在 SLO 页有入口的域名（链到 SLO 页的这个入口）
	SLOHosts []string `json:"sloHosts"`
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
	// UsedByCollection「谁在用」这一节这一轮采没采到：绑定了申领时看 Pod 那一类，没绑定时看 PV 自己那一类
	UsedByCollection ListCollection `json:"usedByCollection"`
	CreatedAt        string         `json:"createdAt"`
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
	// UsedByCollection「谁在用」这一节这一轮采没采到（看 Pod 那一类）
	UsedByCollection ListCollection `json:"usedByCollection"`
	CreatedAt        string         `json:"createdAt"`
}
