// atlhyper_master_v2/model/node.go
// Node Web API 响应类型（camelCase JSON tag，扁平结构，单位已转换）
package model

// NodeItem Node 列表项（扁平，单位已转换）
type NodeItem struct {
	Name         string  `json:"name"`
	Ready        bool    `json:"ready"`
	InternalIP   string  `json:"internalIP"`
	OSImage      string  `json:"osImage"`
	Architecture string  `json:"architecture"`
	CPUCores     float64 `json:"cpuCores"`
	MemoryGiB    float64 `json:"memoryGiB"`
	Schedulable  bool    `json:"schedulable"`
}
