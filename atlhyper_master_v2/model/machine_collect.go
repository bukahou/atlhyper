package model

// MachineCollect 外面的机器上收什么。指标与脚本一直收，不在里面
type MachineCollect struct {
	Logs   string   `json:"logs"`   // 系统日志：warning 警告以上 / all 全部 / off 不收
	Docker bool     `json:"docker"` // 机器上有 Docker 时，容器与它们的日志
	Files  []string `json:"files"`  // 另外的日志文件：绝对路径，可以带 *
	Apps   bool     `json:"apps"`   // 这台机器上的应用用 OpenTelemetry 送来的链路、指标、日志
}

// MachineReadState 那台机器上读不读得了
type MachineReadState string

const (
	MachineReadOK      MachineReadState = "ok"
	MachineReadMissing MachineReadState = "missing" // 没有这个文件；没有 journalctl；没有 Docker，或那时没有在跑
	MachineReadDenied  MachineReadState = "denied"  // 有，但采集器的用户没有权限
	// MachineReadNotAllowed 没有去读：装的时候没有点名，要在那台机器上再跑一次命令
	MachineReadNotAllowed MachineReadState = "not_allowed"
	MachineReadDriver     MachineReadState = "driver" // 容器的日志：那台机器的 Docker 不写成文件
)

// 要收的几样（MachineRead.What）
const (
	MachineReadsTimers        = "timers" // 不用选，一直读
	MachineReadsLogs          = "logs"
	MachineReadsDocker        = "docker"
	MachineReadsContainerLogs = "container_logs"
	MachineReadsFile          = "file"
	MachineReadsApps          = "apps"
)

// MachineRead 要收的一样，读不读得了
type MachineRead struct {
	What  string           `json:"what"`
	Path  string           `json:"path"` // 文件的；其余为空
	State MachineReadState `json:"state"`
}
