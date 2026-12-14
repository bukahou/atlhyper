// atlhyper_master_v2/model/resource_counts.go
// 基础设施的页签个数与 K8s 资源左侧每类的个数（从快照数）
package model

// ResourceCounts GET /api/v2/resources/counts
type ResourceCounts struct {
	// Groups 基础设施的页签：工作负载、Pod、网络、存储、配置、K8s 事件（按页签顺序）
	Groups []ResourceGroupCount `json:"groups"`
	// Sections K8s 资源左侧的分类与每类个数（按显示顺序）
	Sections []ResourceSection `json:"sections"`
}

// ResourceGroupCount 一个页签里一共多少个对象
type ResourceGroupCount struct {
	Key   string `json:"key"` // workloads / pods / network / storage / config / events
	Count int    `json:"count"`
	// First 点页签时先打开的那一类
	First string `json:"first"`
	// Incomplete 这个页签里不是这一轮采到的那几类（按左侧顺序；都采到时为空数组）：
	// 没采到的按 0、沿用的按上次的数算进 Count，页面据它在合计旁标「数不全」
	Incomplete []ResourceGroupGap `json:"incomplete"`
}

// ResourceGroupGap 页签里不是这一轮采到的一类
type ResourceGroupGap struct {
	Kind       string         `json:"kind"`
	Collection ListCollection `json:"collection"` // 与这一类的列表、左侧个数同一个
}

// ResourceSection 左侧的一个分类
type ResourceSection struct {
	Key   string              `json:"key"` // workloads / instances / network / storage / config / policy / records
	Kinds []ResourceKindCount `json:"kinds"`
}

// ResourceKindCount 一类资源的个数
type ResourceKindCount struct {
	Kind  string `json:"kind"` // 小写的 K8s 类型，如 deployment、persistentvolumeclaim
	Group string `json:"group"`
	Count int    `json:"count"`
	// Abnormal 不正常的个数（与清单里状态点是黄 / 红的那些行一致）；这一类没有正常与否之分时为 null
	Abnormal *int `json:"abnormal"`
	// Collection 这一类这一轮的采集情况（与这一类的列表同一个）：没采到时个数为 0 不代表集群里没有
	Collection ListCollection `json:"collection"`
}
