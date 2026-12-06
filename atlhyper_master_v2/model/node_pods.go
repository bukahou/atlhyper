// atlhyper_master_v2/model/node_pods.go
// 节点详情的 Pod 表（GET /api/v2/pods/on-node）：用量与占上限分两列，已结束的单独一组
package model

// 节点 Pod 表的排序键：CPU、内存的「用量」「占上限」四列各自能排，都是从高到低，没有值的排在最后
const (
	NodePodSortCPU       = "cpu"
	NodePodSortCPUPct    = "cpu_pct"
	NodePodSortMemory    = "memory"
	NodePodSortMemoryPct = "memory_pct"
)

// NodePodSorts 允许的排序键（handler 按它校验）
var NodePodSorts = []string{NodePodSortCPU, NodePodSortCPUPct, NodePodSortMemory, NodePodSortMemoryPct}

// ValidNodePodSort 排序键在不在允许的名单里
func ValidNodePodSort(key string) bool {
	for _, k := range NodePodSorts {
		if k == key {
			return true
		}
	}
	return false
}

// NodePods 一个节点上的 Pod：没结束的与已结束的（Succeeded / Failed，K8s 还没清掉）分两组，两组同一种排序
type NodePods struct {
	Sort     string       `json:"sort"`
	Pods     []NodePodRow `json:"pods"`
	Finished []NodePodRow `json:"finished"`
}

// NodePodRow Pod 表的一行
type NodePodRow struct {
	Name         string       `json:"name"`
	Namespace    string       `json:"namespace"`
	Phase        string       `json:"phase"`
	StatusLevel  StatusLevel  `json:"statusLevel"`
	StatusReason string       `json:"statusReason,omitempty"`
	Restarts     int32        `json:"restarts"`
	CPU          NodePodUsage `json:"cpu"`
	Memory       NodePodUsage `json:"memory"`
}

// NodePodUsage 一项资源的用量与占上限
type NodePodUsage struct {
	// Text 用量：CPU 一律毫核（"63m"、"1500m"），内存按 1024 进位（"72.43 MiB"）；没有读数为空串
	Text string `json:"text"`
	// LimitPct 占上限的百分比；有容器没设上限、或没有读数时为 null
	LimitPct *float64 `json:"limitPct"`
}
