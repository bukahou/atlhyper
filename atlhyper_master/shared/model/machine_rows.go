package model

// MachineRows 节点页那张表：K8s 节点与不在 K8s 里的机器一起列，有事的在前
type MachineRows struct {
	Rows []MachineRow `json:"rows"`
	// Troubled 有事的几台
	Troubled int `json:"troubled"`
	// HardwareChecks 各台的硬件一共查了几项（磁盘、温度、供电、风扇、降频）
	HardwareChecks int `json:"hardwareChecks"`
	// NodesMissing K8s 节点的指标没取到：没有列出来的不等于没有
	NodesMissing bool `json:"nodesMissing"`
}

// MachineRow 一台机器
type MachineRow struct {
	Name    string `json:"name"`
	Outside bool   `json:"outside"`
	Role    string `json:"role"` // control-plane / worker；不在 K8s 里的为空
	// Tone 这一台上最要紧的一样，表按它排
	Tone Tone `json:"tone"`
	// Status 与节点表同一套，另有 offline（K8s 说它不在线）
	Status ViewStatus `json:"status"`
	// System 连接跟踪表快满、系统时钟没在对时（NodeMetricsView.SystemTroubles）；都正常、没有读数为空数组
	System []ViewStatus `json:"system"`
	// State 不在 K8s 里的机器有没有声音；K8s 节点为空串
	State       MachineState `json:"state"`
	SilentSince *string      `json:"silentSince"`
	LastSeenAt  *string      `json:"lastSeenAt"`
	// Gauges 只有 cpu、memory、disk（系统盘）三样；没有读数的在 absent 里，没有声音的只有最后一次的 disk
	Gauges NodeGauges `json:"gauges"`
	// NamedVolume 系统盘之外要注意的那块盘（几块时最要紧的），写出是哪一块；都没有事、没有读数为 null
	NamedVolume *NodeVolume `json:"namedVolume"`
	// Health 盘、软 RAID、ZFS、内存里最要紧的那一样；都没有事、没有读数为 null
	Health *HealthNote `json:"health"`
	TempC  *float64    `json:"tempC"`
	// Issues 要注意的硬件
	Issues []HardwareIssue `json:"issues"`
	NIC    *MachineRowNIC  `json:"nic"`  // 没有读数为 null
	Pods   *int            `json:"pods"` // 还没结束的 Pod；不是 K8s 节点、没有读数为 null
	// 上面的脚本与容器；K8s 节点、还没有看到过为 null
	Scripts    *MachineScriptCounts    `json:"scripts"`
	Containers *MachineContainerCounts `json:"containers"`
	Docker     MachineDockerState      `json:"docker"`
}

// MachineRowNIC 物理网卡最近断过没有（各块里最要紧的一种）
type MachineRowNIC struct {
	State NICState `json:"state"`
	Tone  Tone     `json:"tone"`
	Drops int      `json:"drops"`
}

// UnreadNode K8s 里有、这一轮没有读数的节点
type UnreadNode struct {
	Name  string
	Role  string
	Ready bool
}
