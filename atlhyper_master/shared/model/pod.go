// Pod Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// PodItem Pod 列表项（扁平）
type PodItem struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Deployment string `json:"deployment"`
	Ready      string `json:"ready"`
	Phase      string `json:"phase"`
	// StatusLevel 显示等级（后端判定）；StatusReason 有容器故障时为其原因代码（如 CrashLoopBackOff），否则为空
	StatusLevel  StatusLevel `json:"statusLevel"`
	StatusReason string      `json:"statusReason,omitempty"`
	Restarts     int32       `json:"restarts"`
	CPUText      string      `json:"cpuText"`
	MemoryText   string      `json:"memoryText"`
	StartTime    string      `json:"startTime"`
	Node         string      `json:"node"`
	Age          string      `json:"age,omitempty"`
	Usage        PodUsage    `json:"usage"`
}

// PodUsage 当前用量占上限的百分比；没有用量读数、或有容器没设上限时为 null（⛔ 不当成 0）
type PodUsage struct {
	CPULimitPct    *float64 `json:"cpuLimitPct"`
	MemoryLimitPct *float64 `json:"memoryLimitPct"`
	// MemoryTone 内存离上限近不近：warn / crit；不近、说不出时为空串
	MemoryTone Tone `json:"memoryTone"`
}
