// signals.go 后台备哪几类数据：各用哪个指令查、存成哪几份。

package hourstats

import (
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	logmodel "AtlHyper/model_v3/log"
)

// 两组：Station 认不认、备不成时隔多久再试都按组记，一组停下来不耽误另一组
const (
	groupRequests = "链路与日志"
	groupHistory  = "机器与网址"
)

// unsupportedMeans 一个集群不认这一组时会怎样
var unsupportedMeans = map[string]string{
	groupRequests: "长时间范围照旧整段现查",
	groupHistory:  "它们更长的历史先不存，换成新版后从 ClickHouse 里还有的补起",
}

// signal 一类数据：用哪个指令查、存成哪几份、数个数的那份叫什么
type signal struct {
	name   string // 核对与重试按它记
	group  string
	action string
	parts  []string
	counts string
	// sparse 没有读数的整点不存空行：没有就是没有。链路与日志要空行，长时间范围才知道那一小时不用现查
	sparse bool
}

var signals = []signal{
	{name: "traces", group: groupRequests, action: command.ActionQueryTraces, parts: traceParts, counts: apm.HourPartCounts},
	{name: "logs", group: groupRequests, action: command.ActionQueryLogs, parts: []string{partLogs}, counts: logmodel.HourPartCounts},
	{name: history.PartMachines, group: groupHistory, action: command.ActionQueryMetrics, parts: []string{history.PartMachines}, counts: history.PartMachineCounts, sparse: true},
	{name: history.PartSites, group: groupHistory, action: command.ActionQueryMetrics, parts: []string{history.PartSites}, counts: history.PartSiteCounts, sparse: true},
}
