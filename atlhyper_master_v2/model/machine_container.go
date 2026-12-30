package model

// ContainerState 外面的机器上的一个 Docker 容器现在怎样
type ContainerState string

const (
	ContainerRunning ContainerState = "running"
	ContainerStopped ContainerState = "stopped" // 停着，还没有删掉
	ContainerUnknown ContainerState = "unknown" // 最近没有看到这台机器的 Docker
)

// ContainerStates 全部（核对规格用）
func ContainerStates() []ContainerState {
	return []ContainerState{ContainerRunning, ContainerStopped, ContainerUnknown}
}

// MachineContainer 一个容器：表里的一行
type MachineContainer struct {
	Name    string         `json:"name"`
	Image   string         `json:"image"`
	Project string         `json:"project"` // compose 的项目；不是 compose 起的为空
	State   ContainerState `json:"state"`
	Quiet   bool           `json:"quiet"` // 有人让它不提醒
	// UptimeSeconds 在跑的：这一次开了多久；StoppedAt 停着的：什么时候停的
	UptimeSeconds *int64  `json:"uptimeSeconds"`
	StoppedAt     *string `json:"stoppedAt"`
	// CPUPct 占整台机器的百分之几，MemoryBytes 不含文件缓存；没有在跑的、不知道的为 null
	CPUPct      *float64 `json:"cpuPct"`
	MemoryBytes *int64   `json:"memoryBytes"`
	Restarts    int64    `json:"restarts"`
	// Alerting 停了，算出了事；WhyQuiet 停了却不算的原因（containers.Why），其余为空
	Alerting bool   `json:"alerting"`
	WhyQuiet string `json:"whyQuiet"`
}

// MachineContainerCounts 一台机器上的容器：在跑的、停着的几个，停着的里算出了事的几个
type MachineContainerCounts struct {
	Running  int `json:"running"`
	Stopped  int `json:"stopped"`
	Alerting int `json:"alerting"`
}

// MachineDockerState 看不看得到这台机器的 Docker
type MachineDockerState string

const (
	MachineDockerOK      MachineDockerState = "ok"
	MachineDockerOff     MachineDockerState = "off"     // 没有选要收
	MachineDockerMissing MachineDockerState = "missing" // 装的时候没有 Docker，或没有在跑
	MachineDockerDenied  MachineDockerState = "denied"  // 装的时候用不了 Docker 的套接字
	MachineDockerWaiting MachineDockerState = "waiting" // 还没有看到过
	MachineDockerGone    MachineDockerState = "gone"    // 机器有数据，Docker 的没有了：它停了
)

// MachineDockerStates 全部（核对规格用）
func MachineDockerStates() []MachineDockerState {
	return []MachineDockerState{MachineDockerOK, MachineDockerOff, MachineDockerMissing, MachineDockerDenied, MachineDockerWaiting, MachineDockerGone}
}

// MachineLogDrop 最近一小时超过上限、没有存下来的日志
type MachineLogDrop struct {
	Lines          int64  `json:"lines"`
	Bytes          int64  `json:"bytes"`
	LastAt         string `json:"lastAt"` // 最近一条没存的是什么时候的
	BytesPerMinute int64  `json:"bytesPerMinute"`
}
