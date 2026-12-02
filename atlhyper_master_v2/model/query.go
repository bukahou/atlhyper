// atlhyper_master_v2/model/query.go
// 查询选项模型
package model

import "time"

// PodQueryOpts Pod 查询选项
type PodQueryOpts struct {
	Namespace string
	NodeName  string
	Phase     string
	SortBy    string // "" = 快照顺序；PodSortMemory = 内存用量从高到低；PodSortAbnormal = 不正常的在前
	Limit     int
	Offset    int
}

// EventQueryOpts Event 查询选项
type EventQueryOpts struct {
	Type   string // Normal / Warning
	Reason string
	Since  time.Time
	Limit  int
	Offset int
}

// PodSortMemory Pod 列表按当前内存用量从高到低
const PodSortMemory = "memory"

// PodSortAbnormal 不正常的在前：出错 → 有问题 → 其余；同一档里重启多的在前，再按快照顺序（资源清单的默认顺序）
const PodSortAbnormal = "abnormal"
