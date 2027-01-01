// atlhyper_master_v2/model/resource_detail_config.go
// 资源抽屉：配置、策略与命名空间几类的详情（GET /api/v2/{kind}/detail）
package model

// ConfigMapDetail ConfigMap 抽屉（只有键，内容另走 2 级的读内容接口）
type ConfigMapDetail struct {
	// ContentWithheld 里面有 AtlHyper 自己的凭据：内容谁都不给看
	ContentWithheld bool `json:"contentWithheld"`

	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	Keys      []string `json:"keys"`
	// KeySizes 每个键的值有多少字节（按键名排，不传内容；二进制的标出）；旧版 Agent 没报时为空数组
	KeySizes   []ConfigMapKeySize `json:"keySizes"`
	LastChange *string            `json:"lastChange"` // 最近一次改动（变更记录）；没有记录为 null
	UsedBy     []DetailRef        `json:"usedBy"`     // 引用它的工作负载（环境变量或挂载）
	// UsedByCollection「谁在用」这一节这一轮采没采到（四类工作负载里差的那一类；与列表同一个判断）：没采到时 usedBy 为空不代表没人用
	UsedByCollection ListCollection `json:"usedByCollection"`
	CreatedAt        string         `json:"createdAt"`
}

// ConfigMapKeySize 一个键的大小
type ConfigMapKeySize struct {
	Key    string `json:"key"`
	Bytes  int64  `json:"bytes"`
	Binary bool   `json:"binary"`
}

// SecretDetail Secret 抽屉（只有键，内容另走 2 级的读内容接口）
type SecretDetail struct {
	// ContentWithheld 是 AtlHyper 自己用的（或里面有它的凭据）：内容谁都不给看
	ContentWithheld bool `json:"contentWithheld"`

	Name       string      `json:"name"`
	Namespace  string      `json:"namespace"`
	Type       string      `json:"type"` // K8s 原值，前端按语言文件写成话
	Keys       []string    `json:"keys"`
	LastChange *string     `json:"lastChange"`
	UsedBy     []DetailRef `json:"usedBy"` // 引用它的工作负载、拉镜像用它的 ServiceAccount、用它做证书的 Ingress
	// UsedByCollection「谁在用」这一节这一轮采没采到（四类工作负载、ServiceAccount、Ingress 里差的那一类）
	UsedByCollection ListCollection `json:"usedByCollection"`
	CreatedAt        string         `json:"createdAt"`
}

// ServiceAccountDetail ServiceAccount 抽屉
type ServiceAccountDetail struct {
	Name             string      `json:"name"`
	Namespace        string      `json:"namespace"`
	Automount        *bool       `json:"automount"` // 没写为 null（K8s 默认挂）
	Secrets          []string    `json:"secrets"`
	ImagePullSecrets []string    `json:"imagePullSecrets"`
	UsedBy           []DetailRef `json:"usedBy"` // 用它当身份的工作负载
	// UsedByCollection「谁在用」这一节这一轮采没采到（四类工作负载里差的那一类）
	UsedByCollection ListCollection `json:"usedByCollection"`
	CreatedAt        string         `json:"createdAt"`
}

// ResourceQuotaDetail ResourceQuota 抽屉
type ResourceQuotaDetail struct {
	Name      string       `json:"name"`
	Namespace string       `json:"namespace"`
	Status    ViewStatus   `json:"status"` // 同清单
	Scopes    []string     `json:"scopes"`
	Usage     []QuotaUsage `json:"usage"` // 占比高的在前
	CreatedAt string       `json:"createdAt"`
}

// LimitRangeLimit LimitRange 对一种资源的限制（各值为 K8s 原文，没写为空串）
type LimitRangeLimit struct {
	Resource       string `json:"resource"`
	DefaultRequest string `json:"defaultRequest"`
	Default        string `json:"default"`
	Min            string `json:"min"`
	Max            string `json:"max"`
}

// LimitRangeItem LimitRange 的一组（type 为 Container / Pod / PersistentVolumeClaim）
type LimitRangeGroup struct {
	Type   string            `json:"type"`
	Limits []LimitRangeLimit `json:"limits"` // 按资源名排序
}

// LimitRangeDetail LimitRange 抽屉
type LimitRangeDetail struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Groups    []LimitRangeGroup `json:"groups"`
	CreatedAt string            `json:"createdAt"`
}

// NamespaceCount 命名空间里某一类有几个
type NamespaceCount struct {
	Kind     string `json:"kind"` // 小写的 K8s 类型
	Count    int    `json:"count"`
	Abnormal *int   `json:"abnormal"` // 不正常的个数；这一类没有正常与否之分为 null
	// Collection 这一类这一轮的采集情况（与这一类的列表同一个）：没采到时个数是 0 不代表这个命名空间里没有
	Collection ListCollection `json:"collection"`
}

// NamespaceQuota 命名空间里的一个配额（用得最多的那一项）
type NamespaceQuota struct {
	Name   string      `json:"name"`
	Status ViewStatus  `json:"status"`
	Top    *QuotaUsage `json:"top"` // 没有读得懂的项为 null
}

// NamespacePolicy 命名空间里的一条网络策略
type NamespacePolicy struct {
	Name    string `json:"name"`
	Ingress string `json:"ingress"` // 同 NetworkPolicyDetail：not_managed / deny_all / listed
	Egress  string `json:"egress"`
}

// NamespaceDetail Namespace 抽屉
type NamespaceDetail struct {
	Name      string            `json:"name"`
	Phase     string            `json:"phase"`  // Active / Terminating（K8s 原值，前端按语言文件写成话）
	Counts    []NamespaceCount  `json:"counts"` // 只列有对象的类，按固定顺序
	Quotas    []NamespaceQuota  `json:"quotas"`
	Policies  []NamespacePolicy `json:"policies"`
	Labels    map[string]string `json:"labels"`
	CreatedAt string            `json:"createdAt"`
}
