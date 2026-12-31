package machineconfig

import (
	"strconv"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/model_v3/machine"
)

// 我们自己的程序用的：几块在同一个进程里，各是一个采集器。

// ServiceMemoryMiB 整个服务最多用多少内存（安装脚本里的 MemoryMax）；GoMemoryMiB 从多少起让 Go 多回收（GOMEMLIMIT）。
// 平时用 20 多，应用一直不停地送最大的那种时到过 120 上下
const (
	ServiceMemoryMiB = 250
	GoMemoryMiB      = 120
)

// 各块从用到多少起先不收新的（MiB）。
//
// 采集器量的是整个进程用了多少，分不出是哪一块用的，所以按要紧的先后排：应用的最先让，机器自己的指标最后。
// 前面的都不收了、内存自己会下来，轮不到后面的
var (
	memoryApps    = memoryLimit{limit: 80, spike: 30, every: "100ms"} // 收完、还没有存到盘上的排在内存里，一秒能进来十个
	memoryDocker  = memoryLimit{limit: 120, spike: 30}
	memoryLogs    = memoryLimit{limit: 140, spike: 30}
	memoryMetrics = memoryLimit{limit: 180, spike: 30}
)

// 应用往这台机器上送的，同一刻只收一个，别的让它们等一等或晚点再送：一次最多 8 MiB，解开之后还要大几倍，
// 上面那几条线隔一会儿才看一次，挡不住一下子涌进来的。平常的一次几毫秒就收完
const maxAppRequests = 1

const (
	metricsInterval = 15 * time.Second // 与集群里的节点一样密
	// 读一遍要向 systemd 逐个单元地问，不能太密。也不能正好一分钟：定时器多半落在整点上，起来的那一秒撞上它正在跑的话，
	// 往后每一次都撞上，看不到它跑完。53 是质数，与常见的间隔都合不上拍子，又比一分钟短，一分钟一次的一次都不漏
	scriptsInterval = 53 * time.Second
)

// Here 这台机器上现在是什么样，由程序自己看出来
type Here struct {
	Master, Token string        // 主控的地址、这台机器的令牌
	StateRoot     string        // 三个存东西的目录在哪下面，平时是 /var/lib；测试时另给
	Runs          string        // atlhyper-run 记下的在哪几个目录，可以带 *
	MetricsEvery  time.Duration // 多久读一次；0 = metricsInterval

	NamedFiles   string // 点名的文件由 namedfiles 打开、放在哪个目录
	Journal      bool   // 读得了系统日志
	NoScripts    bool   // 没有 systemd，也没有 atlhyper-run：不看脚本
	DockerRoot   string // Docker 把东西放在哪个目录
	DockerSocket string // 从哪个套接字问 Docker
	AppsHTTP     int    // 应用往哪两个端口送
	AppsGRPC     int
	Bridge       string // Docker 网桥的地址；现在没有的为空
}

func (h Here) place(stateDir string, memory memoryLimit) place {
	if h.StateRoot != "" {
		stateDir = h.StateRoot + strings.TrimPrefix(stateDir, "/var/lib")
	}
	return place{master: literal(h.Master), token: literal(h.Token), stateDir: literal(stateDir), memory: memory,
		dockerRoot: literal(h.DockerRoot), dockerSocket: literal(h.DockerSocket),
		appsHTTP: strconv.Itoa(h.AppsHTTP), appsGRPC: strconv.Itoa(h.AppsGRPC), bridge: h.Bridge}
}

// literal 采集器会把配置里的 $ 当成变量展开
func literal(text string) string { return strings.ReplaceAll(text, "$", "$$") }

// ReceiverHardware、ReceiverScripts 在进程里读这台机器的两个：指标，与脚本跑没跑
const (
	ReceiverHardware = "node_metrics"
	ReceiverScripts  = "node_metrics/scripts"
)

// Machine 机器自己的：指标、脚本、系统日志、点名的文件
func (h Here) Machine(plan machine.Plan) ([]byte, error) {
	read := func(set readset.Set, interval time.Duration, job string) map[string]any {
		return map[string]any{"collection_interval": interval.String(), "job": job, "read": string(set), "runs": literal(h.Runs),
			"paths": map[string]any{"proc": "/proc", "sys": "/sys", "root": "/"}}
	}
	every := h.MetricsEvery
	if every == 0 {
		every = metricsInterval
	}
	p := h.place(StateDir, memoryMetrics)
	p.namedFiles = h.NamedFiles
	hardware := read(readset.Machine, every, "node-exporter")
	if !h.NoScripts { // 有 systemd 的才有每小时读盘的那个小程序
		hardware["disks"] = readset.MachineDisks
	}
	if plan.NoPrograms {
		hardware["skip_programs"] = true
	}
	readers := map[string]any{ReceiverHardware: hardware}
	if !h.NoScripts {
		readers[ReceiverScripts] = read(readset.Scripts, scriptsInterval, "scripts")
	}
	c := machinePart(p, plan, h.Journal, readers)
	c.logsGiveWayAt(memoryLogs)
	return yaml.Marshal(c)
}

// Docker 在跑的容器与它们的日志
func (h Here) Docker() ([]byte, error) {
	return yaml.Marshal(dockerPart(h.place(DockerStateDir, memoryDocker)))
}

// Apps 收应用送来的
func (h Here) Apps() ([]byte, error) {
	c := appsPart(h.place(AppsStateDir, memoryApps))
	c.Extensions[IntakeLimit] = map[string]any{"max_requests": maxAppRequests}
	c.Service["extensions"] = []string{"file_storage", IntakeLimit}
	for _, receiver := range c.Receivers {
		for _, protocol := range receiver.(map[string]any)["protocols"].(map[string]any) {
			protocol.(map[string]any)["middlewares"] = []any{map[string]any{"id": IntakeLimit}}
		}
	}
	return yaml.Marshal(c)
}

// IntakeLimit 限着同时收几个请求的那个部件（atlhyper_agent/embedded/intakelimit）
const IntakeLimit = "intake_limit"

// logsGiveWayAt 日志那条管道另有一条线
func (c collectorConfig) logsGiveWayAt(limit memoryLimit) {
	pipelines := c.Service["pipelines"].(map[string]any)
	logs, ok := pipelines["logs"].(map[string]any)
	if !ok {
		return
	}
	c.Processors["memory_limiter/logs"] = limit.processor()
	processors := append([]string{}, logs["processors"].([]string)...)
	processors[0] = "memory_limiter/logs"
	logs["processors"] = processors
}
