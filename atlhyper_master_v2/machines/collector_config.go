package machines

import (
	"strings"

	"sigs.k8s.io/yaml"

	"AtlHyper/model_v3/metrics"
)

// 机器上那一个官方采集器的配置：抓本机的 node-exporter（指标，与脚本跑没跑），存在磁盘上，送到主控。安装脚本带着令牌来要，每次装、每次重跑都是新的。
//
// ⛔ 里面没有令牌、没有别的机器与集群的信息。送到哪、令牌、本机的端口由脚本写在机器上（只有 root 读得到的文件），
// 采集器启动时从环境变量取：
const (
	envAddress          = "ATLHYPER_TO"        // 主控的地址
	envToken            = "ATLHYPER_TOKEN"     // 这台机器的令牌
	envNodeExporterPort = "NODE_EXPORTER_PORT" // node-exporter 听在本机哪个端口
)

// machineStateDir 攒着没送的放在哪（systemd 的 StateDirectory）
const machineStateDir = "/var/lib/atlhyper-machine"

const (
	// maxStoredBytes 主控收不了的时候最多在磁盘上存多少，满了之后新的丢掉。一次抓取约 75 KB，约够存半天
	maxStoredBytes = 200 << 20
	// retryFor 一批最多重试多久。排在后面的到轮着它时才开始算
	retryFor = "24h"
	// maxRetryInterval 最多隔多久试一次：主控回来之后，最多晚这么久接上
	maxRetryInterval = "30s"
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
	Action       string   `json:"action"`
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
			MetricRelabel: append(drop, relabel{[]string{labelName}, strings.Join(keep, "|"), "keep"})}
	}
	return []scrapeJob{
		job("node-exporter", "15s", hardwareCollectors, metrics.MachineHardwareMetrics(), // 与集群里的节点一样密
			relabel{[]string{labelName, labelDevice}, metrics.NodeExporterContainerNICs, "drop"},
			relabel{[]string{labelName, labelDevice}, metrics.NodeExporterEmptyDisks, "drop"}),
		job("scripts", "60s", []string{"systemd", "textfile"}, metrics.ScriptMetrics()),
	}
}

// otherStates 每个单元的每种状态各一条，只有现在的那一种是 1，其余的不送
const otherStates = `metric.name == "` + metrics.MetricUnitState + `" and datapoint.value_double == 0.0`

// renderCollectorConfig 机器上采集器的配置
func renderCollectorConfig() ([]byte, error) {
	return yaml.Marshal(collectorConfig{
		Receivers: map[string]any{"prometheus": map[string]any{"config": map[string]any{"scrape_configs": scrapeNodeExporter()}}},
		Processors: map[string]any{
			"memory_limiter": map[string]any{"check_interval": "1s", "limit_mib": 200, "spike_limit_mib": 40},
			"filter/states":  map[string]any{"error_mode": "ignore", "metric_conditions": []string{otherStates}},
		},
		Exporters: map[string]any{"otlp_http": map[string]any{
			"endpoint": fromEnv(envAddress) + IngestPrefix, // 采集器自己接上 /v1/metrics
			"headers":  map[string]any{"Authorization": "Bearer " + fromEnv(envToken)},
			"timeout":  "40s", // 主控要等 Station 说存下了才回（defaultReceiptLimit）
			"retry_on_failure": map[string]any{
				"enabled": true, "initial_interval": "5s", "max_interval": maxRetryInterval, "max_elapsed_time": retryFor,
			},
			// 一批一批按先后送：接上之后慢慢补，不一下子冲上来。⛔ 不在这里攒批：重送的要与上一次一字不差，Station 才认得出
			"sending_queue": map[string]any{
				"storage": "file_storage", "sizer": "bytes", "queue_size": maxStoredBytes, "num_consumers": 1,
			},
		}},
		Extensions: map[string]any{"file_storage": map[string]any{
			"directory": machineStateDir, "recreate": true, // 断电把文件写坏了时换一份新的，不停在起不来
			"compaction": map[string]any{"directory": machineStateDir, "on_start": true, "on_rebound": true, "cleanup_on_start": true,
				"rebound_needed_threshold_mib": 50, "rebound_trigger_threshold_mib": 10},
		}},
		Service: map[string]any{
			"extensions": []string{"file_storage"},
			"pipelines": map[string]any{"metrics": map[string]any{
				"receivers": []string{"prometheus"}, "processors": []string{"memory_limiter", "filter/states"}, "exporters": []string{"otlp_http"},
			}},
			"telemetry": map[string]any{"metrics": map[string]any{"level": "none"}, "logs": map[string]any{"level": "info"}},
		},
	})
}

// fromEnv 采集器启动时从环境变量取
func fromEnv(name string) string { return "${env:" + name + "}" }
