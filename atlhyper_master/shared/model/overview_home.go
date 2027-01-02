package model

// HomeApps 总览「应用」那张表：一个应用在一组环境里一行。有问题的在前，其次正式的，再按忙不忙
type HomeApps struct {
	Window DataWindow `json:"window"`
	Apps   []HomeApp  `json:"apps"`
	// Fine 正常的服务一共几个（还说不准的不算）
	Fine int `json:"fine"`
}

// HomeApp 一个应用在一组环境里
type HomeApp struct {
	// App 应用名；说不出是哪个应用时为空串
	App     string `json:"app"`
	Outside bool   `json:"outside"`
	// EnvGroup 哪一组环境；Environments 里面的服务写的环境名（空串 = 没有写）
	EnvGroup     string           `json:"envGroup"`
	Environments []string         `json:"environments"`
	Services     []HomeAppService `json:"services"` // 从调进来的排到被调的
	// RPS、P95Ms 只算从外面进来的请求：同一个应用里互相调用的不重复算。几个服务都收外面的时，RPS 相加，P95Ms 取最慢的那个
	RPS   float64 `json:"rps"`
	P95Ms float64 `json:"p95Ms"`
	// Entries 收外面请求的是哪几个服务（完整名字）
	Entries []string `json:"entries"`
	// Tone 最要紧的那个服务的颜色；Troubled 状态不正常的几个，Unknown 还说不准的几个
	Tone     Tone `json:"tone"`
	Troubled int  `json:"troubled"`
	Unknown  int  `json:"unknown"`
}

// HomeAppService 应用里的一个服务：身份由服务清单给，这里只说是哪一个、好不好
type HomeAppService struct {
	Namespace   string     `json:"namespace"`
	Name        string     `json:"name"`
	Environment string     `json:"environment"`
	Status      ViewStatus `json:"status"`
}

// HomeMachines 总览「机器」那张表：K8s 节点与不在 K8s 里的机器一起列。有问题的在前，其余节点在前、按名字排
type HomeMachines struct {
	Machines []HomeMachine `json:"machines"`
	// NodesMissing K8s 节点的指标没取到：没有列出来的不等于没有
	NodesMissing bool `json:"nodesMissing"`
}

// HomeMachine 一台机器；用量没有读数时为 null
type HomeMachine struct {
	Name    string `json:"name"`
	Outside bool   `json:"outside"`
	// System 连接跟踪表快满、系统时钟没在对时，与节点表那一行同一份；都没有为空数组
	System []ViewStatus `json:"system"`
	// CPUPending 刚接上：CPU 要两次采样才算得出
	CPUPending bool     `json:"cpuPending"`
	CPUPct     *float64 `json:"cpuPct"`
	MemoryPct  *float64 `json:"memoryPct"`
	DiskPct    *float64 `json:"diskPct"` // 系统盘；DiskTone 是它的颜色，没有读数为 unknown
	DiskTone   Tone     `json:"diskTone"`
	// NamedVolume 系统盘之外要注意的那块盘（见 MachineRow）
	NamedVolume *NodeVolume `json:"namedVolume"`
	// Health 盘、软 RAID、ZFS、内存里最要紧的那一样（见 MachineRow）
	Health *HealthNote `json:"health"`
	Status ViewStatus  `json:"status"`
	// State 不在 K8s 里的机器有没有声音（见 MachineState）；K8s 节点为空串
	State MachineState `json:"state"`
	// SilentSince 从什么时候起没有声音；有声音、是 K8s 节点时为 null
	SilentSince *string `json:"silentSince"`
}
