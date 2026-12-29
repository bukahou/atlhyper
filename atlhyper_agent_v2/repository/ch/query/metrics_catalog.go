// metrics_catalog.go 是 Agent 依赖的 node-exporter 指标全集 —— 采集与查询两端的唯一对齐点。
//
// 两个消费方：
//   - 采集器只留清单里的：生成它的配置时用 metrics.NodeExporterKeepRegex()，决定"采什么"
//   - 契约自检 VerifyMetricsCollected 按本清单核对 ClickHouse 里"采到了没有"
//
// 为什么需要它：
//
//	2026-08 实测 Agent 查询引用 55 个 node_* 指标，而 Collector 只 keep 了 16 个 ——
//	39 个"查而不采"，PSI / TCP / VMStat / 系统资源 四张卡片长期空白且无任何报错。
//	与此前 kube_* 的"采而不查"（65 个指标 9600 万行无人读）是同一种病的镜像。
//	根因都是两端各自演进、没有单一对齐点。
//
// 维护规则（由 metrics_catalog_test.go 强制）：
//   - metrics*.go / summary.go 的 SQL 每引用一个新 node_* 指标，必须同步加进本清单
//   - 清单里的每一项必须在 SQL 中被实际使用（不允许"预留"）
//   - 改完清单后各台机器上的采集器要换成同一个版本生成的配置，新加的指标才采得到
//
// 为什么不给 node_* 做契约层（像 ingress_* 那样）：
//
//	node-exporter 是 Prometheus 生态的事实标准，十年未变且没有第二个实现；
//	ingress 做契约是因为实现会换（Traefik → Cilium），这里不存在该风险。
//	套一层 machine_cpu_* 之类的别名只会为一致性牺牲可读性。
package query

import "AtlHyper/model_v3/metrics"

// hardwareDependentMetrics 清单里只有特定硬件才提供的指标（值为说明）。
//
// 这些指标照常列在清单里、照常采集；区别只在契约自检：集群里没有对应硬件时它们必然
// 没有数据，自检据此把它们与「采集配置漂移」分开，不报错。
var hardwareDependentMetrics = map[string]string{
	"node_hwmon_in_lcrit_alarm_volts": "带欠压告警位的板子（如树莓派）",
}

// optionalMetrics 可以没有的指标（值为没有时怎样）：照常列在清单里、照常采集，但采集器的配置还没更新、
// 或内核太旧（5.5 之前不记刷写）时没有，查询那边会改用别的数，契约自检不报错。
var optionalMetrics = map[string]string{
	metricDiskFlushes:      "磁盘写入慢不慢改看写入平均",
	metricDiskFlushSeconds: "磁盘写入慢不慢改看写入平均",
}

// NodeExporterMetrics 见 metrics.NodeExporterMetrics：采集两处（各台节点上的 Agent、不在 K8s 里的机器）与这里的查询用同一份
var NodeExporterMetrics = metrics.NodeExporterMetrics

// missingMetrics 把清单里近期没有数据的指标分成三类：
//   - drifted：任何节点都应该有，缺了说明 Collector 的 keep regex 与清单漂移
//   - hardwareAbsent：只有特定硬件才提供，集群里没有这种硬件时必然缺席，不是漂移
//   - optionalAbsent：可以没有（optionalMetrics），查询那边改用别的数
func missingMetrics(collected map[string]struct{}) (drifted, hardwareAbsent, optionalAbsent []string) {
	for _, name := range NodeExporterMetrics {
		if _, ok := collected[name]; ok {
			continue
		}
		if _, hardwareDependent := hardwareDependentMetrics[name]; hardwareDependent {
			hardwareAbsent = append(hardwareAbsent, name)
		} else if _, optional := optionalMetrics[name]; optional {
			optionalAbsent = append(optionalAbsent, name)
		} else {
			drifted = append(drifted, name)
		}
	}
	return drifted, hardwareAbsent, optionalAbsent
}
