package machine

import "time"

// Containers 一台机器最近一次看到的在跑的 Docker 容器。停了的不在里面
type Containers struct {
	Machine string      `json:"machine"` // 登记的名字
	At      time.Time   `json:"at"`      // 那一次是什么时候（那台机器的时钟）
	List    []Container `json:"list"`
}

// Container 一个在跑的容器
type Container struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	// Project compose 的项目，OneOff 是 compose run 起的一次性的；不是 compose 起的为空、假
	Project string `json:"project,omitempty"`
	OneOff  bool   `json:"oneOff,omitempty"`
	// CPUPct 用了几个核的百分之几（一个核跑满是 100）；刚起来、还算不出时为 nil
	CPUPct        *float64 `json:"cpuPct,omitempty"`
	MemoryBytes   int64    `json:"memoryBytes"`
	Restarts      int64    `json:"restarts"`
	UptimeSeconds int64    `json:"uptimeSeconds"`
}
