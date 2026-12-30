package collectorconfig

import (
	"path"
	"slices"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

// containerLogsDir 容器的标准输出由运行时写在这台机器的这个目录里：<命名空间>_<Pod>_<UID>/<容器>/<第几次启动>.log
const containerLogsDir = "/var/log/pods"

const (
	// containerLogPoll 多久看一次有没有新的行。Station 攒批本来就等 15 秒（flushEvery），看得再勤也不会早入库；
	// 每看一次都要把各个文件打开一遍、把读到哪了写一遍
	containerLogPoll = time.Second

	// containerLogFiles 同时读几个文件（一半给正在写的，一半给换下来还没读完的）。每个手里最多压着 100 行，它决定内存
	containerLogFiles = 16

	// containerLogLine 一行最长多少字节。再长的断成几行，内容不少。
	// 定成这么多：一批最多约 300 条，按这个长度算也不超过 Station 一次肯收的 20 MiB；超过的会被当成「不用重试」丢掉
	containerLogLine = 48 << 10

	// containerLogFileLine 文件里一行最长多少字节，包括运行时加在前面的时间等。运行时自己会把长行断开（containerd 每段 16 KiB），
	// 平时到不了；没有断开的后半截没有时间、认不出是哪一行的，不要
	containerLogFileLine = 64 << 10

	// containerLogAge 第一次打开时，机器上还留着的旧日志最多往回收多久。
	// 不能不限：表按天分区，ClickHouse 一次写入跨 100 个以上的分区会整批拒绝，而很少打日志的容器几个月的都在一个文件里
	containerLogAge = 7 * 24 * time.Hour
)

// fileLogReceiver 从文件里一行一行读日志
type fileLogReceiver struct {
	Include         []string          `json:"include"`
	StartAt         string            `json:"start_at"`
	PollInterval    string            `json:"poll_interval"`
	ConcurrentFiles int               `json:"max_concurrent_files"`
	Encoding        string            `json:"encoding"`
	KeepLeading     bool              `json:"preserve_leading_whitespaces"`
	KeepTrailing    bool              `json:"preserve_trailing_whitespaces"`
	MaxLine         int               `json:"max_log_size"`
	WhenLonger      string            `json:"max_log_size_behavior"`
	IncludeFileName bool              `json:"include_file_name"`
	IncludeFilePath bool              `json:"include_file_path"`
	Storage         string            `json:"storage"`
	Retry           retryPolicy       `json:"retry_on_failure"`
	Operators       []containerParser `json:"operators"`
}

// containerParser 认运行时写的格式（时间、标准输出还是标准错误、一行断成的几段），从路径里取命名空间、Pod、容器
type containerParser struct {
	Type       string `json:"type"`
	MaxLogSize int    `json:"max_log_size"`
	OnError    string `json:"on_error"`
}

// readContainerLogs 读点名的命名空间里各个容器的标准输出。
//
//   - 范围写在路径里：别的命名空间的文件根本不打开，不是读了再丢。
//   - 从头读起：机器上还留着的也收进来。读到哪了记在 storage 里，换了 Pod 也接着读，不会重来。
//   - 换下来的文件也读（运行时把写满的 0.log 改名成 0.log.20261226-203000）：Station 停得久、或者打得太快时，没读完的就在里面。
//     再往前的已经压缩了，不读。
//   - 空白与认不出的字节都留着：默认会去掉行尾的空格、把不合 UTF-8 的字节换掉，而一行断成几段时，断开处正好是空格或半个汉字，
//     接回来就和原来不一样了。
//   - 送不出去时停在原地一直重试，不往下读：文件本身就是缓冲。
func readContainerLogs(namespaces []string) fileLogReceiver {
	receiver := fileLogReceiver{
		StartAt:         "beginning",
		PollInterval:    containerLogPoll.String(),
		ConcurrentFiles: containerLogFiles,
		Encoding:        "utf-8-raw",
		KeepLeading:     true,
		KeepTrailing:    true,
		MaxLine:         containerLogFileLine,
		WhenLonger:      "truncate",
		IncludeFilePath: true, // containerParser 从路径里取名字
		Storage:         extensionLogPositions,
		Retry:           retryForever(),
		Operators:       []containerParser{{Type: "container", MaxLogSize: containerLogLine, OnError: "drop"}},
	}
	for _, namespace := range namespaces {
		current := path.Join(containerLogsDir, namespace+"_*", "*", "*.log")
		receiver.Include = append(receiver.Include, current, current+".????????-??????")
	}
	return receiver
}

// filePositions 各个文件读到哪了。记录坏了（机器突然断电）就改名放在一边、从头记：不这样采集器会一直起不来，节点指标也跟着没有
type filePositions struct {
	Directory string `json:"directory"`
	Recreate  bool   `json:"recreate"`
}

type logFilter struct {
	ErrorMode string `json:"error_mode"`
	// Conditions 对得上任何一条的就丢掉
	Conditions []string `json:"log_conditions"`
}

func dropOldLogs() logFilter {
	return logFilter{ErrorMode: ignoreErrors, Conditions: []string{
		`log.time < Now() - Duration("` + shortDuration(containerLogAge) + `")`,
	}}
}

// noQueue 导出不带队列：送到了才算完，送的时候上一步等着
type noQueue struct {
	Enabled bool `json:"enabled"`
}

// sendLogsToStation 与节点指标分开送。
//
// 节点指标抓到了就得收下，要排队；日志不用排：不带队列，送不出去时读文件的那一头跟着停住，等 Station 好了从停的地方接着读，
// 内存里只有手上的那几批。两样共用一条队列的话，日志一多就把节点指标挤出去了。
func sendLogsToStation(stationURL string) otlpHTTPExporter {
	return otlpHTTPExporter{Endpoint: literal(stationURL), Timeout: "10s", Retry: retryForever(), Queue: noQueue{}}
}

// shapeContainerLogs 写上级别，去掉只在读文件时用得到的两个属性：分段的标记，和文件的路径（命名空间、Pod、容器已经从里面取出来了）。
// 正文不动。
//
// 一行看着像 JSON、解析不了是常有的事（断开的、本来就不是的），所以算不出来时不记日志
func shapeContainerLogs() transform {
	return transform{ErrorMode: silentErrors, Logs: []statementsGroup{{Context: "log", Statements: append(recognizeLogLevel(),
		`delete_key(attributes, "logtag")`,
		`delete_key(attributes, "log.file.path")`,
	)}}}
}

// addContainerLogs 单独一条管道。
//
// 机器名由这里写：Station 能按 Pod 名补上它，但只对还在的 Pod；而最想看的往往是刚被删掉的那一个
func addContainerLogs(c *config, p AgentParams) {
	c.Receivers[receiverContainerLogs] = readContainerLogs(p.Logs.Namespaces)
	c.Processors[processorOldLogs] = dropOldLogs()
	c.Processors[processorNode] = resourceProcessor{Attributes: []attributeAction{insertAttribute("k8s.node.name", p.NodeName)}}
	c.Processors[processorContainerLogs] = shapeContainerLogs()
	c.Exporters[exporterStationLogs] = sendLogsToStation(p.StationURL)
	c.Extensions[extensionLogPositions] = filePositions{Directory: literal(p.Logs.PositionDir), Recreate: true}
	c.Service.Extensions = append(c.Service.Extensions, extensionLogPositions)
	c.Service.Pipelines["logs"] = pipeline{
		Receivers:  []string{receiverContainerLogs},
		Processors: []string{processorMemoryLogs, processorOldLogs, processorNode, processorContainerLogs},
		Exporters:  []string{exporterStationLogs},
	}
}

// check 核对收哪些容器的日志；own 是采集器自己所在的命名空间
func (l LogParams) check(own string) error {
	if len(l.Namespaces) == 0 {
		return nil
	}
	var found problems
	for i, namespace := range l.Namespaces {
		switch {
		case len(validation.IsDNS1123Label(namespace)) > 0:
			found.add("收日志的命名空间 %q 不是合规的名字：只能有小写字母、数字与 -，首尾是字母或数字，最多 63 个字", namespace)
		case slices.Contains(l.Namespaces[:i], namespace):
			found.add("收日志的命名空间 %q 写了两次", namespace)
		case namespace == own:
			found.add("收日志的命名空间里不能有 %q：AtlHyper 自己就在里面，它报的每个错又会被当成日志收走、再引出新的错，绕圈停不下来", namespace)
		}
	}
	if !path.IsAbs(l.PositionDir) {
		found.add("记各个日志文件读到哪了的目录要写绝对路径，现在是 %q", l.PositionDir)
	}
	return found.join()
}
