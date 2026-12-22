// atlhyper_master_v2/model/convert/node.go
// cluster.Node → model.NodeItem / model.NodeDetail 转换函数
// 包含 K8s CPU/Memory 单位转换
package convert

import (
	"strconv"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// NodeItem 转换为列表项（扁平，单位已转换）
func NodeItem(src *cluster.Node) model.NodeItem {
	return model.NodeItem{
		Name:         src.Summary.Name,
		Ready:        src.Summary.Ready == "True",
		InternalIP:   src.Addresses.InternalIP,
		OSImage:      src.Info.OSImage,
		Architecture: src.Info.Architecture,
		CPUCores:     cpuToFloat(src.Capacity.CPU),
		MemoryGiB:    memToGiB(src.Capacity.Memory),
		Schedulable:  src.Summary.Schedulable,
	}
}

// cpuToFloat 将 K8s CPU 字符串转换为核心数（float64）
// "4" → 4.0, "500m" → 0.5, "4000m" → 4.0, "123456789n" → 0.123
func cpuToFloat(s string) float64 {
	milli, _ := model_v3.ParseCPU(s) // 认不出时 0：页面上没有「不知道多少核」的写法
	return float64(milli) / 1000.0
}

// memToGiB 将 K8s Memory 字符串转换为 GiB（float64）
// "8Gi" → 8.0, "16384Mi" → 16.0, "1073741824" → 1.0
func memToGiB(s string) float64 {
	bytes, _ := model_v3.ParseMemory(s)
	return float64(bytes) / (1024 * 1024 * 1024)
}

// parseInt 解析整数字符串
func parseInt(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}
