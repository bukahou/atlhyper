package model

// MachineApps 一台外面的机器上的应用
type MachineApps struct {
	// Receiver 应用往哪里送；没有选、还没有装上为 null
	Receiver *MachineAppReceiver `json:"receiver"`
	Services []MachineService    `json:"services"` // 最近一天跑在上面的服务，请求多的在前
	Drops    []MachineAppDrop    `json:"drops"`    // 最近一小时超过上限、没有存下来的；没有的为空数组
	// SpansPerMinute 一台机器每分钟大约最多存多少段链路
	SpansPerMinute int64 `json:"spansPerMinute"`
}

// MachineAppReceiver 那台机器上收应用数据的口：安装脚本开好之后报回来的
type MachineAppReceiver struct {
	HTTPPort int `json:"httpPort"` // OTLP/HTTP
	GRPCPort int `json:"grpcPort"` // OTLP/gRPC
	// DockerAddress 容器里的应用连得到的地址（Docker 的网桥）；没有 Docker 为空串
	DockerAddress string `json:"dockerAddress"`
}

// MachineService 跑在这台机器上的一个服务。数是这个服务的（几台机器合起来），与服务列表一样
type MachineService struct {
	Name        string  `json:"name"`
	Namespace   string  `json:"namespace"`
	Environment string  `json:"environment"`
	Traced      bool    `json:"traced"` // 最近 15 分钟有没有请求；没有时下面几个数都是 0（不是真的 0，页面不显示）
	RPS         float64 `json:"rps"`
	ErrorPct    float64 `json:"errorPct"`
	P95Ms       float64 `json:"p95Ms"`
	LastSeenAt  string  `json:"lastSeenAt"`
	// AlsoOn 同一个服务另外还跑在哪几台机器上
	AlsoOn []string `json:"alsoOn"`
}

// MachineAppDrop 最近一小时超过上限、没有存下来的一种应用数据
type MachineAppDrop struct {
	Kind           string `json:"kind"`  // traces / metrics / logs
	Items          int64  `json:"items"` // 几段链路、几个指标、几条日志
	Bytes          int64  `json:"bytes"`
	LastAt         string `json:"lastAt"`
	BytesPerMinute int64  `json:"bytesPerMinute"` // 一台机器每分钟最多存多少
}
