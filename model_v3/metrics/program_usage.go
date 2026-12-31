package metrics

import (
	"regexp"
	"slices"
	"time"
)

// 每个程序用了多少：Agent 按 cgroup（服务、登录会话、容器）合好，只送用得多的几个与整台的合计。
// 名字与类型照 OpenTelemetry 的语义约定（process.*、container.id、disk.io.direction），约定里没有的才自己起。
const (
	MetricProgramCPU    = "process.cpu.utilization" // 当前值：上一次读到现在，占整台机器所有核的几分之几（0–1）
	MetricProgramMemory = "process.memory.usage"    // 可增可减的累计值，字节：不含随时能腾出来的文件缓存
	MetricProgramDiskIO = "process.disk.io"         // 增量，字节：从 StartTimeUnix 到 TimeUnix 之间读写了多少，按 AttrDiskDirection 分

	// MetricProgramsOff 这台机器上关着、没有去读：值一直是 1，隔 ProgramRestEvery 说一次。有了它，关着与 Agent 旧才分得开
	MetricProgramsOff = "atlhyper.program.off"

	AttrProgramName   = "process.executable.name" // 程序名，或脚本的文件名。一个服务、容器合起来的一行没有这一项
	AttrProgramUnit   = "systemd.unit.name"       // 哪个服务，带 .service
	AttrContainerID   = "container.id"            // 哪个容器
	AttrContainerName = "container.name"
	AttrDiskDirection = "disk.io.direction"
	AttrProgramKind   = "atlhyper.program.kind" // 约定里没有：ProgramKind

	DiskRead  = "read"
	DiskWrite = "write"
)

// 隔多久读一次
const (
	ProgramCPUEvery  = 15 * time.Second
	ProgramRestEvery = time.Minute // 内存与读写
)

// ProgramUsageMetrics 每个程序用了多少的那几个指标，连同说关着的那一个
func ProgramUsageMetrics() []string {
	return []string{MetricProgramCPU, MetricProgramMemory, MetricProgramDiskIO, MetricProgramsOff}
}

// ProgramKind 一行说的是什么
type ProgramKind string

const (
	ProgramService   ProgramKind = "service"   // 系统里的一个服务
	ProgramTimer     ProgramKind = "timer"     // 定时器起的服务
	ProgramSession   ProgramKind = "session"   // 有人登录之后跑的；没有程序名的一行是认不出是哪个程序的那些合起来
	ProgramContainer ProgramKind = "container" // 不归 K8s 管的容器
	ProgramPods      ProgramKind = "pods"      // 这台节点上所有的 Pod 合起来
	ProgramPlain     ProgramKind = "program"   // 只知道是哪个程序（Mac），同名的合起来
	ProgramTotal     ProgramKind = "total"     // 整台机器一共
)

// ProgramKinds 一行可以是哪几种（ProgramTotal 不是一行，另放）
var ProgramKinds = []ProgramKind{ProgramService, ProgramTimer, ProgramSession, ProgramContainer, ProgramPods, ProgramPlain}

// ProgramKey 是谁：曲线按它接起来。是不是定时器起的不在里面，那是看到定时器之后才知道的
type ProgramKey struct {
	Unit      string // 服务的名字，带 .service
	Program   string // 程序名或脚本的文件名
	Container string // 容器的编号
	Pods      bool
}

// ProgramUsage 一台机器一段时间里每个程序用了多少
type ProgramUsage struct {
	// Reported 这段时间里收到过每个程序的用量；Alive 收到过这台机器别的指标
	Reported bool `json:"reported"`
	Alive    bool `json:"alive"`
	// Off 这段时间里它的 Agent 说过关着。中途关的、打开的，Reported 也是真的
	Off bool `json:"off,omitempty"`
	// Lists 按 ProgramResources 的先后；没有收到的那一样不在里面
	Lists []ProgramList `json:"lists"`
}

// ProgramResource 哪一样
type ProgramResource string

const (
	ProgramCPU    ProgramResource = "cpu"    // 占整台机器的百分之几
	ProgramMemory ProgramResource = "memory" // 字节
	ProgramDisk   ProgramResource = "disk"   // 读与写合起来，字节每秒
	ProgramRead   ProgramResource = "read"
	ProgramWrite  ProgramResource = "write"
)

// ProgramResources 全部，连同先后
var ProgramResources = []ProgramResource{ProgramCPU, ProgramMemory, ProgramDisk, ProgramRead, ProgramWrite}

// ProgramList 一样东西：一格一格的合计，与用得最多的几个
type ProgramList struct {
	Resource    ProgramResource `json:"resource"`
	StepSeconds int             `json:"stepSeconds"`
	// Times 有数的那几格，一格开始的时刻；Total 与各行的 Values 和它一一对应
	Times []time.Time  `json:"times"`
	Total []float64    `json:"total"`
	Rows  []ProgramRow `json:"rows"` // 平均用得最多的在前
}

// ProgramRow 一个程序每格的平均；那一格里没有它的为 0
type ProgramRow struct {
	Kind      ProgramKind `json:"kind"`
	Unit      string      `json:"unit,omitempty"`      // 去掉了 .service
	Program   string      `json:"program,omitempty"`   // 见 AttrProgramName
	Container string      `json:"container,omitempty"` // 容器的名字，不知道时是编号的前 12 位
	Values    []float64   `json:"values"`
}

// programName 程序名、服务名里能有的字：名字是机器上来的，会进页面、通知与给模型的内容
var programName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9:_.@+\\-]{0,127}$`)

// ValidProgramName 这个名字收不收
func ValidProgramName(name string) bool { return programName.MatchString(name) }

// plainProgramName Mac 上的程序名里常有空格与括号；系统最多给 16 个字，放得宽的只有这么短
var plainProgramName = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9 :_.@+()\\-]{0,31}$`)

// ValidPlainProgramName ProgramPlain 的名字收不收
func ValidPlainProgramName(name string) bool { return plainProgramName.MatchString(name) }

// ValidProgramKind 是不是一行可以有的那几种
func ValidProgramKind(kind ProgramKind) bool { return slices.Contains(ProgramKinds, kind) }
