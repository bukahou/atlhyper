package model

// 不在 K8s 里的机器：设置页的登记、基础设施页的那张表、一台的详情

// MachineState 一台机器现在怎样
type MachineState string

const (
	MachineWaiting MachineState = "waiting" // 登记了，还没有收到过它的数据
	MachineOK      MachineState = "ok"      // 有数据
	MachineSilent  MachineState = "silent"  // 没有声音
	MachineOff     MachineState = "off"     // 没有声音，但它平时就会关机
	MachineUnknown MachineState = "unknown" // 这个集群的 Station 没有来取，说不出它有没有声音
)

// MachineIntake 一个集群现在接不接得了外面的机器
type MachineIntake string

const (
	MachineIntakeReady       MachineIntake = "ready"
	MachineIntakeOffline     MachineIntake = "station_offline"  // Station 没连着
	MachineIntakeOutdated    MachineIntake = "station_outdated" // Station 是旧版，要升级
	MachineIntakeNoTelemetry MachineIntake = "no_telemetry"     // 没有装遥测，没有地方存
)

// MachineView 一台机器：表里的一行
type MachineView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OS   string `json:"os"` // 如 Ubuntu 24.04.1 LTS；不知道为空

	CPUCores    int   `json:"cpuCores"` // 0 = 不知道
	MemoryBytes int64 `json:"memoryBytes"`
	// 用量（百分比）；没有读数为 null。没有声音时 CPU、内存没有，磁盘是最后一次的
	CPUPct    *float64 `json:"cpuPct"`
	MemoryPct *float64 `json:"memoryPct"`
	DiskPct   *float64 `json:"diskPct"`

	// Scripts 上面的脚本几个、几个有事；还没有看到过为 null
	Scripts *MachineScriptCounts `json:"scripts"`
	// Containers 上面的 Docker 容器几个；还没有看到过为 null。Docker 看不看得到
	Containers *MachineContainerCounts `json:"containers"`
	Docker     MachineDockerState      `json:"docker"`

	State MachineState `json:"state"`
	// Status 有数据时与节点同一套：memory_tight / disk / ok / unknown
	Status       ViewStatus `json:"status"`
	LastSeenAt   *string    `json:"lastSeenAt"`  // 最近一次收到数据；从来没有为 null
	SilentSince  *string    `json:"silentSince"` // 从什么时候起没有声音；有声音为 null
	SometimesOff bool       `json:"sometimesOff"`

	// Collect 收什么；Outdated 那台机器上要再跑一次命令；Switching 改过了，那台机器上的 Agent 一会儿自己换上，不用跑命令
	Collect   MachineCollect `json:"collect"`
	Outdated  bool           `json:"outdated"`
	Switching bool           `json:"switching"`
	// OldInstall 是最早那一版装的：上面还没有脚本、容器、日志这几样，再跑一次命令才有
	OldInstall bool `json:"oldInstall"`
	// OfficialPrograms 还是早先那种装法：几个官方程序、几个服务。照样能用，再跑一次命令就换成现在的一个程序
	OfficialPrograms bool `json:"officialPrograms"`
	// FollowsChanges 装着现在的程序：改了收什么它自己换上
	FollowsChanges bool `json:"followsChanges"`
	// RerunCommand 要在那台机器上再跑一次时的命令：由装着的程序核对过安装脚本再跑。它核对不了的为空，用下载脚本的那条
	RerunCommand string `json:"rerunCommand"`
	// Program 上面的程序是哪一版，要不要更新
	Program MachineProgram `json:"program"`
	// Reads 要收的各样，那台机器上现在读不读得了（早先那种装法的，是装的时候）；从来没有送回来过时是空的
	Reads []MachineRead `json:"reads"`
	// Model 是哪一款，如 Mac mini (2024)；只有 Mac 报，别的为空
	Model string       `json:"model"`
	Lacks MachineLacks `json:"lacks"`

	// Reading 现在的指标，只给后端的别的查询用；没有读数为 nil
	Reading *NodeMetricsView `json:"-"`

	CreatedAt     string `json:"createdAt"`
	CreatedBy     string `json:"createdBy"` // 看不了「谁做的」的人为空
	TokenIssuedAt string `json:"tokenIssuedAt"`
}

// MachineList 一个集群下面的机器
type MachineList struct {
	Machines []MachineView `json:"machines"`
	Silent   int           `json:"silent"` // 几台没有声音；平时会关机的不算
	Intake   MachineIntake `json:"intake"`
	// PublicURL 主控配置里写着的对外地址；没写为空，命令里用打开网页的那个
	PublicURL          string `json:"publicUrl"`
	SilentAfterSeconds int    `json:"silentAfterSeconds"` // 多久没有数据算没有声音
	// Updates 这个集群里各台机器上的程序怎样更新
	Updates MachineUpdates `json:"updates"`
}

// MachineIssued 登记一台、换一枚令牌的结果
type MachineIssued struct {
	Machine MachineView `json:"machine"`
	Token   string      `json:"token"` // 只给这一次
}

// MachineDetail 一台机器的详情
type MachineDetail struct {
	Machine   MachineView `json:"machine"`
	ClusterID string      `json:"clusterId"`
	// Node 现在的指标，与节点同一个样子；没有读数为 null
	Node *NodeMetricsView `json:"node"`
	// Gauges 最上面那一排仪表；没有读数为 null
	Gauges *NodeGauges `json:"gauges"`
	// Hardware 硬件有没有要注意的；没有读数时 checks 为 0
	Hardware HardwareFindings `json:"hardware"`
	// Notes 系统里不对的几句：连接跟踪表快满、没在对时、最近有进程因为内存不够被终止；没有为空数组
	Notes    []Phrase         `json:"notes"`
	Silences []MachineSilence `json:"silences"` // 最近几次没有声音，新的在前
	Scripts  []MachineScript  `json:"scripts"`  // 自己加的在前，系统自带的在后
	// Containers 算出了事的在前；删掉了的不在里面
	Containers []MachineContainer `json:"containers"`
	LogDrop    *MachineLogDrop    `json:"logDrop"` // 最近一小时没有存下来的日志；没有的为 null
	Apps       MachineApps        `json:"apps"`
}

// MachineSilence 一次没有声音
type MachineSilence struct {
	StartedAt string  `json:"startedAt"`
	EndedAt   *string `json:"endedAt"` // 还没有声音为 null
	Seconds   int64   `json:"seconds"` // 一共多久；还没有声音的到现在为止
}

// MachineAddInput 登记一台
type MachineAddInput struct {
	ClusterID    string         `json:"clusterId"`
	Name         string         `json:"name"`
	SometimesOff bool           `json:"sometimesOff"`
	Collect      MachineCollect `json:"collect"`
}

// MachineUpdateInput 改一台；一次正好改一样
type MachineUpdateInput struct {
	SometimesOff *bool           `json:"sometimesOff"`
	Collect      *MachineCollect `json:"collect"`
}
