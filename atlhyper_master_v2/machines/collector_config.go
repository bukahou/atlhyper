package machines

import (
	"strings"

	"sigs.k8s.io/yaml"

	"AtlHyper/model_v3/metrics"
)

// 机器上那一个官方采集器的配置：抓本机的 node-exporter（指标，与脚本跑没跑），存在磁盘上，送到主控。安装脚本带着令牌来要，每次装、每次重跑都是新的。
//
// ⛔ 里面没有令牌、没有别的机器与集群的信息。送到哪、令牌、本机的端口与目录由脚本写在机器上，采集器启动时从环境变量取：
const (
	envAddress          = "ATLHYPER_TO"        // 主控的地址
	envToken            = "ATLHYPER_TOKEN"     // 这台机器的令牌
	envNodeExporterPort = "NODE_EXPORTER_PORT" // node-exporter 听在本机哪个端口
	envDockerRoot       = "DOCKER_ROOT"        // Docker 把东西放在哪个目录
	envRootDevice       = "ROOT_DEVICE"        // 根分区真的设备名
)

// 攒着没送的、日志读到哪了放在哪（systemd 的 StateDirectory）。看 Docker 的那一个另有自己的
const (
	machineStateDir = "/var/lib/atlhyper-machine"
	dockerStateDir  = "/var/lib/atlhyper-machine-docker"
)

const (
	// maxStoredBytes 主控收不了的时候指标最多在磁盘上存多少，满了之后新的丢掉。一次抓取约 75 KB，约够存半天
	maxStoredBytes = 200 << 20
	// maxStoredLogs 日志另外最多存多少：日志多的时候不能把指标挤掉
	maxStoredLogs = 100 << 20
	// retryFor 一批最多重试多久。排在后面的到轮着它时才开始算
	retryFor = "24h"
	// maxRetryInterval 最多隔多久试一次：主控回来之后，最多晚这么久接上
	maxRetryInterval = "30s"

	// logsPerBatch 日志一批最多几条，maxLogLine 一条最长多少字节：合起来不能超过主控一批收得下的（maxBatchBytes），超过的会被当场丢掉
	logsPerBatch = 200
	maxLogLine   = 16 << 10
)

type collectorConfig struct {
	Receivers  map[string]any `json:"receivers"`
	Processors map[string]any `json:"processors"`
	Exporters  map[string]any `json:"exporters"`
	Extensions map[string]any `json:"extensions"`
	Service    map[string]any `json:"service"`
}

type relabel struct {
	SourceLabels []string `json:"source_labels"`
	Regex        string   `json:"regex"`
	Action       string   `json:"action,omitempty"`
	TargetLabel  string   `json:"target_label,omitempty"`
	Replacement  string   `json:"replacement,omitempty"`
}

type scrapeJob struct {
	Name     string `json:"job_name"`
	Interval string `json:"scrape_interval"`
	// Params 只要这几个采集项的（collect[]）
	Params        map[string][]string `json:"params"`
	Static        []scrapeTargets     `json:"static_configs"`
	MetricRelabel []relabel           `json:"metric_relabel_configs"`
}

type scrapeTargets struct {
	Targets []string `json:"targets"`
}

// hardwareCollectors 机器自己的指标用到的采集项（node-exporter 默认都开着）
var hardwareCollectors = []string{"arp", "conntrack", "cpu", "cpufreq", "diskstats", "entropy", "filefd", "filesystem", "hwmon", "loadavg", "meminfo",
	"netclass", "netdev", "netstat", "os", "pressure", "sockstat", "softnet", "stat", "thermal_zone", "timex", "uname", "vmstat"}

const (
	labelName   = "__name__"
	labelDevice = "device"
)

// scrapeNodeExporter 分两份抓：脚本的隔得久一些，读一遍要向 systemd 逐个单元地问
func scrapeNodeExporter() []scrapeJob {
	job := func(name, interval string, collectors, keep []string, drop ...relabel) scrapeJob {
		return scrapeJob{Name: name, Interval: interval, Params: map[string][]string{"collect[]": collectors},
			Static:        []scrapeTargets{{Targets: []string{"127.0.0.1:" + fromEnv(envNodeExporterPort)}}},
			MetricRelabel: append(drop, relabel{SourceLabels: []string{labelName}, Regex: strings.Join(keep, "|"), Action: "keep"})}
	}
	return []scrapeJob{
		job("node-exporter", "15s", hardwareCollectors, metrics.MachineHardwareMetrics(), // 与集群里的节点一样密
			relabel{SourceLabels: []string{labelName, labelDevice}, Regex: metrics.NodeExporterContainerNICs, Action: "drop"},
			relabel{SourceLabels: []string{labelName, labelDevice}, Regex: metrics.NodeExporterEmptyDisks, Action: "drop"},
			// 有的内核把根分区只叫 /dev/root，读写却记在真的设备名上：换成真的，两边才对得上
			relabel{SourceLabels: []string{labelDevice}, Regex: "/dev/root", TargetLabel: labelDevice, Replacement: fromEnv(envRootDevice)}),
		job("scripts", "60s", []string{"systemd", "textfile"}, metrics.ScriptMetrics()),
	}
}

// otherStates 每个单元的每种状态各一条，只有现在的那一种是 1，其余的不送
const otherStates = `metric.name == "` + metrics.MetricUnitState + `" and datapoint.value_double == 0.0`

// ConfigPart 要哪一份配置
type ConfigPart struct {
	// Docker 看 Docker 的那一个采集器的；否则是读指标、系统日志与文件的那一个
	Docker bool
	// Apps 收这台机器上的应用送来的
	Apps bool
	// Bridge 收应用的那一份另开在 Docker 的网桥上
	Bridge bool
	// NoJournal 那台机器上没有 journalctl，或读不了系统日志：不写这一项，写了采集器会起不来
	NoJournal bool
}

// renderCollectorConfig 机器上采集器的配置。看 Docker 的另起一个：它要的权限大得多，Docker 停了它就起不来，不能连累机器自己的指标。收应用的也另起一个（collector_apps.go）
func renderCollectorConfig(collect Collect, part ConfigPart) ([]byte, error) {
	if part.Docker {
		return yaml.Marshal(dockerCollector())
	}
	if part.Apps {
		return yaml.Marshal(appsCollector(part.Bridge))
	}
	return yaml.Marshal(machineCollector(collect, !part.NoJournal))
}

// baseCollector 两份都一样的：内存上限、存在磁盘上、送到主控
func baseCollector(stateDir string) collectorConfig {
	return collectorConfig{
		Receivers:  map[string]any{},
		Processors: map[string]any{"memory_limiter": map[string]any{"check_interval": "1s", "limit_mib": 200, "spike_limit_mib": 40}},
		Exporters:  map[string]any{"otlp_http": sendToMaster(maxStoredBytes)},
		Extensions: map[string]any{"file_storage": map[string]any{
			"directory": stateDir, "recreate": true, // 断电把文件写坏了时换一份新的，不停在起不来
			"compaction": map[string]any{"directory": stateDir, "on_start": true, "on_rebound": true, "cleanup_on_start": true,
				"rebound_needed_threshold_mib": 50, "rebound_trigger_threshold_mib": 10},
		}},
		Service: map[string]any{
			"extensions": []string{"file_storage"},
			"telemetry":  map[string]any{"metrics": map[string]any{"level": "none"}, "logs": map[string]any{"level": "info"}},
		},
	}
}

func sendToMaster(maxStored int) map[string]any {
	return map[string]any{
		"endpoint": fromEnv(envAddress) + IngestPrefix, // 采集器自己接上 /v1/metrics、/v1/logs
		"headers":  map[string]any{"Authorization": "Bearer " + fromEnv(envToken)},
		"timeout":  "40s", // 主控要等 Station 说存下了才回（defaultReceiptLimit）
		"retry_on_failure": map[string]any{
			"enabled": true, "initial_interval": "5s", "max_interval": maxRetryInterval, "max_elapsed_time": retryFor,
		},
		// 一批一批按先后送：接上之后慢慢补，不一下子冲上来。⛔ 不在这里攒批：重送的要与上一次一字不差，Station 才认得出
		"sending_queue": map[string]any{"storage": "file_storage", "sizer": "bytes", "queue_size": maxStored, "num_consumers": 1},
	}
}

func pipelineOf(receivers, processors, exporters []string) map[string]any {
	return map[string]any{"receivers": receivers, "processors": processors, "exporters": exporters}
}

// addLogs 日志另走一条，另排一队：指标不和它抢。系统日志是一条一条出来的，先攒成批再排队
func (c collectorConfig) addLogs(pipelines map[string]any, receivers ...string) {
	c.Processors["batch/logs"] = map[string]any{"timeout": "5s", "send_batch_size": logsPerBatch, "send_batch_max_size": logsPerBatch}
	c.Processors["transform/logs"] = map[string]any{"error_mode": "ignore", "log_statements": []any{map[string]any{"context": "log", "statements": []string{shortenJournal}}}}
	c.Exporters["otlp_http/logs"] = sendToMaster(maxStoredLogs)
	pipelines["logs"] = pipelineOf(receivers, []string{"memory_limiter", "transform/logs", "batch/logs"}, []string{"otlp_http/logs"})
}

func machineCollector(collect Collect, journal bool) collectorConfig {
	c := baseCollector(machineStateDir)
	c.Receivers["prometheus"] = map[string]any{"config": map[string]any{"scrape_configs": scrapeNodeExporter()}}
	c.Processors["filter/states"] = map[string]any{"error_mode": "ignore", "metric_conditions": []string{otherStates}}
	pipelines := map[string]any{"metrics": pipelineOf([]string{"prometheus"}, []string{"memory_limiter", "filter/states"}, []string{"otlp_http"})}
	var logs []string
	if journal && collect.Logs != LogsOff {
		c.Receivers["journald"] = readJournal(collect.Logs)
		logs = append(logs, "journald")
	}
	if len(collect.Files) > 0 {
		c.Receivers["file_log/files"] = readFiles(collect.Files)
		logs = append(logs, "file_log/files")
	}
	if len(logs) > 0 {
		c.addLogs(pipelines, logs...)
	}
	c.Service["pipelines"] = pipelines
	return c
}

// shortenJournal 系统日志的一条没有上限（程序崩溃时的整段堆栈），太长的截掉：一批太大会被整批丢掉。文件里的在读的时候就断开了
const shortenJournal = `truncate_all(body, 16384) where IsMap(body)`

// journalFields 系统日志一条有二十多个字段，只送用得到的：整条命令行这一类里面可能有密码
var journalFields = []string{"MESSAGE", "PRIORITY", "SYSLOG_IDENTIFIER", "_SYSTEMD_UNIT", "UNIT"}

// readJournal 系统日志：从装好那一刻起的，读到哪了记在磁盘上。我们自己的几个服务不送：送不出去时它们自己会写日志，越写越多
func readJournal(level LogLevel) map[string]any {
	priority := "warning"
	if level == LogsAll {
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

// readFiles 点名的文件：从装好那一刻起写进去的；之后新出现的文件从头读
func readFiles(files []string) map[string]any {
	include := make([]string, len(files))
	for i, f := range files {
		include[i] = strings.ReplaceAll(f, "$", "$$") // 采集器会把配置里的 $ 当成变量展开
	}
	return map[string]any{
		"include": include, "exclude": []string{"/**/*.gz", "/**/*.xz", "/**/*.zst", "/**/*.bz2", "/**/*.zip"}, // 换下来压缩了的
		"start_at": "end", "storage": "file_storage", "poll_interval": "1s", "max_log_size": maxLogLine, "max_concurrent_files": 64,
		"include_file_path": true, "include_file_name": false, "on_truncate": "read_whole_file",
	}
}

// dockerCollector 在跑的容器与它们的日志
func dockerCollector() collectorConfig {
	c := baseCollector(dockerStateDir)
	unused, kept := map[string]any{"enabled": false}, map[string]any{"enabled": true}
	c.Receivers["docker_stats"] = map[string]any{
		"endpoint": "unix:///var/run/docker.sock", "collection_interval": "60s", "timeout": "20s",
		"api_version": "", // 与那台机器上的 Docker 商量用哪一版；写死的话太旧、太新的都连不上
		// 是不是 compose 起的、是不是一次性的：判「停了」用
		"container_labels_to_metric_labels": map[string]string{"com.docker.compose.project": metrics.LabelComposeProject, "com.docker.compose.oneoff": metrics.LabelComposeOneOff},
		"metrics": map[string]any{
			metrics.MetricContainerCPU: kept, metrics.MetricContainerMemory: kept, metrics.MetricContainerRestarts: kept, metrics.MetricContainerUptime: kept,
			"container.blockio.io_service_bytes_recursive": unused, "container.cpu.usage.kernelmode": unused, "container.cpu.usage.total": unused, "container.cpu.usage.usermode": unused,
			"container.memory.file": unused, "container.memory.percent": unused, "container.memory.total_cache": unused, "container.memory.usage.limit": unused,
			"container.network.io.usage.rx_bytes": unused, "container.network.io.usage.rx_dropped": unused, "container.network.io.usage.tx_bytes": unused, "container.network.io.usage.tx_dropped": unused,
		},
	}
	// 停着的 docker_stats 不给：看目录还在不在，认得出是停了还是删掉了
	c.Receivers["file_stats"] = map[string]any{
		"include": fromEnv(envDockerRoot) + "/containers/*", "collection_interval": "60s",
		"metrics": map[string]any{metrics.MetricFileCount: kept, metrics.MetricFileChanged: kept, "file.size": unused},
	}
	c.Receivers["file_log/docker"] = map[string]any{
		"include": []string{fromEnv(envDockerRoot) + "/containers/*/*-json.log"}, "start_at": "end", "storage": "file_storage", "poll_interval": "1s",
		"max_log_size": 64 << 10, "max_concurrent_files": 64, "include_file_path": true, "include_file_name": false, "on_truncate": "read_whole_file",
		"operators": []any{map[string]any{"type": "container", "format": "docker", "add_metadata_from_filepath": false, "on_error": "drop_quiet"}},
	}
	pipelines := map[string]any{"metrics": pipelineOf([]string{"docker_stats", "file_stats"}, []string{"memory_limiter"}, []string{"otlp_http"})}
	c.addLogs(pipelines, "file_log/docker")
	c.Service["pipelines"] = pipelines
	return c
}

// fromEnv 采集器启动时从环境变量取
func fromEnv(name string) string { return "${env:" + name + "}" }
