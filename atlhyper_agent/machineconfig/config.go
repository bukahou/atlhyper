package machineconfig

import (
	"cmp"

	"AtlHyper/model_v3/machine"
)

// 攒着没送的、日志读到哪了放在哪（systemd 的 StateDirectory），一块一个目录。
// ⛔ 不改，下面各个部件的名字也不改（文件按部件起名）：以前装着的机器换成现在的程序时，还没有送完的就在里面
const (
	StateDir       = "/var/lib/atlhyper-machine"
	DockerStateDir = "/var/lib/atlhyper-machine-docker"
	AppsStateDir   = "/var/lib/atlhyper-machine-apps"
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

	// LogsPerBatch 日志一批最多几条，MaxLogLine 一条最长多少字节：合起来不能超过主控一批收得下的（maxBatchBytes），超过的会被当场丢掉
	LogsPerBatch = 200
	MaxLogLine   = 16 << 10
)

type collectorConfig struct {
	Receivers  map[string]any `json:"receivers"`
	Processors map[string]any `json:"processors"`
	Exporters  map[string]any `json:"exporters"`
	Extensions map[string]any `json:"extensions"`
	Service    map[string]any `json:"service"`
}

// place 因机器而异的几样。官方程序启动时从环境变量取，我们自己的程序直接填
type place struct {
	master, token      string // 主控的地址、这台机器的令牌
	stateDir           string
	memory             memoryLimit
	dockerRoot         string // Docker 把东西放在哪个目录
	dockerSocket       string
	appsHTTP, appsGRPC string // 收应用的两个端口
	bridge             string // Docker 网桥的地址；不另开在上面的为空
	namedFiles         string // 点名的文件由 namedfiles 打开、放在哪个目录；给官方程序的为空，照路径读
	// compactOnStart 每次起来先把存着的文件整理一遍。只给官方程序：库（filestorage 0.151.0）整理时会换掉正开着的文件，
	// 与它自己定时看文件多大的那一个撞上，读写之间没有锁
	compactOnStart bool
}

// memoryLimit 用到多少就先不收（MiB）：过了 limit-spike 不收新的，过了 limit 另外逼着回收
type memoryLimit struct {
	limit, spike int
	every        string // 多久看一次；不写是一秒
}

func (m memoryLimit) processor() map[string]any {
	return map[string]any{"check_interval": cmp.Or(m.every, "1s"), "limit_mib": m.limit, "spike_limit_mib": m.spike}
}

// base 几块都一样的：内存上限、存在磁盘上
func (p place) base() collectorConfig {
	// 大而空的由 on_rebound 整理，起来以后几秒就看一次
	compaction := map[string]any{"directory": p.stateDir, "on_rebound": true, "cleanup_on_start": true, "rebound_needed_threshold_mib": 50, "rebound_trigger_threshold_mib": 10}
	if p.compactOnStart {
		compaction["on_start"] = true
	}
	return collectorConfig{
		Receivers:  map[string]any{},
		Processors: map[string]any{"memory_limiter": p.memory.processor()},
		Exporters:  map[string]any{},
		Extensions: map[string]any{"file_storage": map[string]any{
			"directory": p.stateDir, "recreate": true, // 断电把文件写坏了时换一份新的，不停在起不来
			"compaction": compaction,
		}},
		Service: map[string]any{
			"extensions": []string{"file_storage"},
			"telemetry":  map[string]any{"metrics": map[string]any{"level": "none"}, "logs": map[string]any{"level": "info"}},
		},
	}
}

// send 送到主控：path 是哪一组地址（采集器自己接上 /v1/metrics、/v1/logs），maxStored 送不出去时最多存多少
func (p place) send(path string, maxStored int) map[string]any {
	return map[string]any{
		"endpoint": p.master + path,
		"headers":  map[string]any{"Authorization": "Bearer " + p.token},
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
func (c collectorConfig) addLogs(p place, pipelines map[string]any, receivers ...string) {
	c.Processors["batch/logs"] = map[string]any{"timeout": "5s", "send_batch_size": LogsPerBatch, "send_batch_max_size": LogsPerBatch}
	c.Processors["transform/logs"] = map[string]any{"error_mode": "ignore", "log_statements": []any{map[string]any{"context": "log", "statements": []string{shortenJournal}}}}
	c.Exporters["otlp_http/logs"] = p.send(machine.IngestPath, maxStoredLogs)
	pipelines["logs"] = pipelineOf(receivers, []string{"memory_limiter", "transform/logs", "batch/logs"}, []string{"otlp_http/logs"})
}
