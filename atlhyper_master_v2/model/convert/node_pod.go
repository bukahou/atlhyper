package convert

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// NodePodRow 节点 Pod 表的一行：用量一列一个单位（CPU 毫核、内存 1024 进位），占上限与 Pod 清单同一个算法（PodUsage）
func NodePodRow(src *cluster.Pod, replaced cluster.ReplacedPods) model.NodePodRow {
	pct := PodUsage(src)
	return model.NodePodRow{
		Name:         src.Summary.Name,
		Namespace:    src.Summary.Namespace,
		Phase:        src.Status.Phase,
		StatusLevel:  PodShownLevel(src, replaced),
		StatusReason: PodStatusReason(src),
		Restarts:     src.Status.Restarts,
		CPU:          model.NodePodUsage{Text: CPUMilliText(src.Status.CPUUsage), LimitPct: pct.CPULimitPct},
		Memory:       model.NodePodUsage{Text: MemoryUsageText(src.Status.MemoryUsage), LimitPct: pct.MemoryLimitPct},
	}
}

// CPUMilliText CPU 用量 → 毫核（"0m"、"63m"、"1500m"），超过一核也不换成核数；没有读数为空串，写法认不出时原样
func CPUMilliText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	milli, ok := model_v3.ParseCPU(raw)
	if !ok {
		return raw
	}
	return fmt.Sprintf("%dm", milli)
}
