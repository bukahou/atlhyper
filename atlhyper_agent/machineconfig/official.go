package machineconfig

import (
	"strings"

	"sigs.k8s.io/yaml"

	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 给官方程序的那几份：以前装着的机器上，一块一个服务，官方采集器去抓官方的 node_exporter。安装脚本带着令牌来要，写成文件。
//
// ⛔ 里面没有令牌、没有别的机器与集群的信息。送到哪、令牌、本机的端口与目录由脚本写在机器上，采集器启动时从环境变量取：
const (
	envAddress          = "ATLHYPER_TO"        // 主控的地址
	envToken            = "ATLHYPER_TOKEN"     // 这台机器的令牌
	envNodeExporterPort = "NODE_EXPORTER_PORT" // node-exporter 听在本机哪个端口
	envDockerRoot       = "DOCKER_ROOT"        // Docker 把东西放在哪个目录
	envRootDevice       = "ROOT_DEVICE"        // 根分区真的设备名
	envAppsHTTP         = "APPS_HTTP_PORT"     // 应用往哪两个端口送
	envAppsGRPC         = "APPS_GRPC_PORT"
	envAppsDocker       = "APPS_DOCKER" // Docker 网桥的地址：容器里的应用连得到
)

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

// OfficialPart 要哪一份配置
type OfficialPart struct {
	// Docker 看 Docker 的那一个采集器的；否则是读指标、系统日志与文件的那一个
	Docker bool
	// Apps 收这台机器上的应用送来的
	Apps bool
	// Bridge 收应用的那一份另开在 Docker 的网桥上
	Bridge bool
	// NoJournal 那台机器上没有 journalctl，或读不了系统日志：不写这一项，写了采集器会起不来
	NoJournal bool
}

// RenderOfficial 官方程序用的配置。各块是各自的服务，内存各算各的
func RenderOfficial(plan machine.Plan, part OfficialPart) ([]byte, error) {
	p := place{master: fromEnv(envAddress), token: fromEnv(envToken), memory: memoryLimit{limit: 200, spike: 40}, compactOnStart: true}
	switch {
	case part.Docker:
		p.stateDir, p.dockerRoot, p.dockerSocket = DockerStateDir, fromEnv(envDockerRoot), DockerSocket
		return yaml.Marshal(dockerPart(p))
	case part.Apps:
		p.stateDir, p.appsHTTP, p.appsGRPC = AppsStateDir, fromEnv(envAppsHTTP), fromEnv(envAppsGRPC)
		if part.Bridge {
			p.bridge = fromEnv(envAppsDocker)
		}
		return yaml.Marshal(appsPart(p))
	}
	p.stateDir = StateDir
	return yaml.Marshal(machinePart(p, plan, !part.NoJournal, map[string]any{"prometheus": map[string]any{"config": map[string]any{"scrape_configs": scrapeNodeExporter()}}}))
}

// fromEnv 采集器启动时从环境变量取
func fromEnv(name string) string { return "${env:" + name + "}" }
