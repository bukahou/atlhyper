package machine

import "time"

// Containers 一台机器上的 Docker 容器，最近一次看到的
type Containers struct {
	Machine string    `json:"machine"` // 登记的名字
	At      time.Time `json:"at"`      // 看 Docker 的采集器最近一次报的时刻（那台机器的时钟）；一个容器都没有时也报
	// SeenAt 在跑的那几个（List）是什么时候看到的；一个在跑的都没有时为零
	SeenAt time.Time   `json:"seenAt"`
	List   []Container `json:"list"`
	// Stopped 停着的：不在跑，它的目录还在。删掉了的不在里面
	Stopped []StoppedContainer `json:"stopped"`
	// Partial 停着的太多，Stopped 里只有最近变过的那些：不在里面的说不出还在不在
	Partial bool `json:"partial,omitempty"`
}

// StoppedContainer 一个停着的容器
type StoppedContainer struct {
	ID string `json:"id"`
	// ChangedAt 它的目录最近一次变过是什么时候：起来、停下来时 Docker 都会重写里面的文件
	ChangedAt time.Time `json:"changedAt"`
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
