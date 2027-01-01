package metrics

import (
	"math"
	"slices"
)

// SummarizeNodes 由节点列表派生集群概览 —— 纯函数，不查库。
//
// 2026-09-11 ClickHouse 负载排查：Agent 的 Dashboard 刷新曾同时调用
// GetMetricsSummary 与 ListAllNodeMetrics，而前者内部就是后者再聚合，
// 于是每个周期 8 节点 × 17 条 SQL 白跑一遍（占单 agent 查询量 48%）。
// 聚合逻辑放到模型层后，repository 与 service 共用同一份，谁拿到列表谁就能算概览。
func SummarizeNodes(nodes []NodeMetrics) *Summary {
	s := &Summary{
		TotalNodes:  len(nodes),
		OnlineNodes: len(nodes),
	}
	if len(nodes) == 0 {
		return s
	}

	// 还没有数的、没采到的不当 0 算进去
	var cpu, mem usageStats
	var maxTemp float64
	for i := range nodes {
		nm := &nodes[i]
		if nm.HasRates(SectionCPU) {
			cpu.add(nm.CPU.UsagePct)
		}
		if !slices.Contains(nm.Unavailable, SectionMemory) {
			mem.add(nm.Memory.UsagePct)
		}
		maxTemp = max(maxTemp, nm.Temperature.CPUTempC)
	}

	s.AvgCPUPct, s.MaxCPUPct = cpu.avgAndMax()
	s.AvgMemPct, s.MaxMemPct = mem.avgAndMax()
	s.MaxCPUTemp = roundTo(maxTemp, 1)
	return s
}

// usageStats 几台节点的用量：合计、最高、有几台
type usageStats struct{ sum, max, n float64 }

func (u *usageStats) add(pct float64) { u.sum, u.max, u.n = u.sum+pct, max(u.max, pct), u.n+1 }

func (u *usageStats) avgAndMax() (avg, highest float64) {
	if u.n == 0 {
		return 0, 0
	}
	return roundTo(u.sum/u.n, 2), roundTo(u.max, 2)
}

// roundTo 四舍五入到指定小数位（NaN/Inf → 0，与 agent 查询层的同名函数一致）
func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}
