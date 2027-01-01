package model

// 外面的机器上的程序：是哪一版、要不要更新、更新到哪一步了

// MachineProgramState 一台机器上的程序与主控带着的比
type MachineProgramState string

// MachineProgramWhy 旧了，为什么不能从网页更新
type MachineProgramWhy string

// MachineUpdatePhase 一次更新到哪一步了
type MachineUpdatePhase string

// MachineUpdateReason 为什么没有换成，取值见 model_v3/machine 的 UpdateReason
type MachineUpdateReason string

// MachineProgram 一台机器上的程序
type MachineProgram struct {
	Version string `json:"version"` // 早先的几个官方程序、还没有说过的为空
	// State 与主控带着的比：current / web（旧了，能从网页更新）/ by_command（旧了，要到那台机器上跑命令）/ newer / unknown（说不出新旧）
	State MachineProgramState `json:"state"`
	// Why by_command 时为什么：unsigned（主控这一版没有签名）/ no_updater（再跑一次命令就有了）/ turned_off（安装时关掉了）；别的为空
	Why       MachineProgramWhy `json:"why"`
	CanUpdate bool              `json:"canUpdate"` // 现在点得了：能从网页更新、在送数据、没有在排在换
	Update    *MachineUpdate    `json:"update"`    // 最近的一次；从来没有过为 null
}

// MachineUpdate 从网页更新一台机器上的程序：最近的一次
type MachineUpdate struct {
	Version string `json:"version"`
	From    string `json:"from"`
	// Phase queued（等前面的）/ asked（等它来问）/ downloading / replacing（换上了，正在看成不成）/ done / failed（用着的还是原来那一版）
	Phase MachineUpdatePhase `json:"phase"`
	// Reason 没有换成时为什么；别的为空
	Reason  MachineUpdateReason `json:"reason"`
	By      string              `json:"by"` // 谁点的；自动的、看不了「谁做的」的人为空
	Auto    bool                `json:"auto"`
	AskedAt string              `json:"askedAt"`
	PhaseAt string              `json:"phaseAt"`
}

// MachineUpdates 一个集群里各台机器上的程序怎样更新
type MachineUpdates struct {
	// Carried 主控带着的是哪一版；没有带着的为空。Signed 签过名、能从网页更新。BuiltAt 是什么时候的，本地构建的说不出为 null
	Carried   string  `json:"carried"`
	Signed    bool    `json:"signed"`
	BuiltAt   *string `json:"builtAt"`
	Auto      bool    `json:"auto"`      // 主控升级之后，机器自己一台一台换
	Updatable int     `json:"updatable"` // 现在点「全部」会排上几台
	Running   int     `json:"running"`   // 在排、在换的几台
	// StoppedBy 换成现在这一版没有换成的几台：后面的没有接着换，自动更新也停在这一版
	StoppedBy []string `json:"stoppedBy"`
}

// MachineUpdateAllInput 一个集群下面能换的全部，一台一台换
type MachineUpdateAllInput struct {
	ClusterID string `json:"clusterId"`
}

// MachineUpdateAllResult 排上了几台
type MachineUpdateAllResult struct {
	Queued int `json:"queued"`
}

// MachineAutoUpdateInput 开、关一个集群的自动更新
type MachineAutoUpdateInput struct {
	ClusterID string `json:"clusterId"`
	Enabled   *bool  `json:"enabled"`
}
