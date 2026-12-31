package machineconfig

import (
	"maps"
	"regexp"
	"slices"

	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// otherStates 每个单元的每种状态各一条，只有现在的那一种是 1，其余的不送
const otherStates = `metric.name == "` + metrics.MetricUnitState + `" and datapoint.value_double == 0.0`

// machinePart 机器自己的：指标与脚本由 readers 给（两种程序各有各的读法），加上系统日志与点名的文件。
// journal 为假是那台机器上没有 journalctl，或读不了系统日志：写了这一项采集器会起不来
func machinePart(p place, plan machine.Plan, journal bool, readers map[string]any) collectorConfig {
	c := p.base()
	maps.Copy(c.Receivers, readers)
	c.Exporters["otlp_http"] = p.send(machine.IngestPath, maxStoredBytes)
	c.Processors["filter/states"] = map[string]any{"error_mode": "ignore", "metric_conditions": []string{otherStates}}
	pipelines := map[string]any{"metrics": pipelineOf(slices.Sorted(maps.Keys(readers)), []string{"memory_limiter", "filter/states"}, []string{"otlp_http"})}
	var logs []string
	if journal && plan.Logs != machine.LogsOff {
		c.Receivers["journald"] = readJournal(plan.Logs)
		logs = append(logs, "journald")
	}
	if len(plan.Files) > 0 {
		c.Receivers[ReceiverFiles] = p.readFiles(plan.Files)
		logs = append(logs, ReceiverFiles)
	}
	if len(logs) > 0 {
		c.addLogs(p, pipelines, logs...)
	}
	c.Service["pipelines"] = pipelines
	return c
}

// shortenJournal 系统日志的一条没有上限（程序崩溃时的整段堆栈），太长的截掉：一批太大会被整批丢掉。文件里的在读的时候就断开了
const shortenJournal = `truncate_all(body, 16384) where IsMap(body)`

// journalFields 系统日志一条有二十多个字段，只送用得到的：整条命令行这一类里面可能有密码
var journalFields = []string{"MESSAGE", "PRIORITY", "SYSLOG_IDENTIFIER", "_SYSTEMD_UNIT", "UNIT"}

// readJournal 系统日志：从装好那一刻起的，读到哪了记在磁盘上。我们自己的几个服务不送：送不出去时它们自己会写日志，越写越多
func readJournal(level string) map[string]any {
	priority := "warning"
	if level == machine.LogsAll {
		priority = "debug"
	}
	fields := make([]string, len(journalFields))
	for i, f := range journalFields {
		fields[i] = "body." + f
	}
	return map[string]any{
		"start_at": "end", "storage": "file_storage", "priority": priority, "all": true, "convert_message_bytes": true,
		"operators": []any{
			map[string]any{"type": "filter", "expr": `body._SYSTEMD_UNIT != nil and body._SYSTEMD_UNIT startsWith "atlhyper-machine-"`},
			map[string]any{"type": "retain", "fields": fields},
		},
	}
}

const (
	// ReceiverFiles 读点名的文件的部件
	ReceiverFiles = "file_log/files"
	// FileHead 它看开头多少字节认一个文件
	FileHead = 1000
)

// readFiles 点名的文件：从点名那一刻起写进去的；之后新出现的文件从头读
func (p place) readFiles(files []string) map[string]any {
	include := make([]string, len(files))
	for i, f := range files {
		include[i] = literal(f)
	}
	receiver := map[string]any{
		"include": include, "exclude": []string{"/**/*.gz", "/**/*.xz", "/**/*.zst", "/**/*.bz2", "/**/*.zip"}, // 换下来压缩了的
		"start_at": "end", "storage": "file_storage", "poll_interval": "1s", "max_log_size": MaxLogLine, "max_concurrent_files": 64,
		"include_file_path": true, "include_file_name": false, "on_truncate": "read_whole_file",
	}
	if p.namedFiles != "" { // 里面的都是准许读的、已经打开的；路径写回原来的。点名时就有的内容另外记成读过了（embedded/filemarks）
		receiver["start_at"], receiver["fingerprint_size"] = "beginning", FileHead
		receiver["include"] = []string{literal(p.namedFiles) + "/**"}
		receiver["operators"] = []any{map[string]any{"type": "regex_replace", "field": `attributes["log.file.path"]`, "regex": literal("^" + regexp.QuoteMeta(p.namedFiles)), "replace_with": ""}}
	}
	return receiver
}
