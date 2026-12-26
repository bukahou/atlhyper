package aiops

import "time"

// DependencyBlame 一起事件多出来的时间或失败，大半花在同一个数据库、集群外面的地址上，而它平时不是这样：源头是那一处。
// 那一处自己没有单独的检测，按调用它的一侧记的算
type DependencyBlame struct {
	// Kind SharedDatabase / SharedExternal；Name 数据库是「种类:库名」，外部地址是主机名
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Failing 它在出错；假 = 变慢
	Failing bool `json:"failing"`
	// Since 从哪一刻起
	Since time.Time `json:"since"`
	// NowMs、UsualMs 调它一次平均多久：现在、出事之前；NowErrorPct、UsualErrorPct 失败的百分比
	NowMs         float64 `json:"nowMs"`
	UsualMs       float64 `json:"usualMs"`
	NowErrorPct   float64 `json:"nowErrorPct"`
	UsualErrorPct float64 `json:"usualErrorPct"`
	// SharePct 多出来的时间（或失败）里它占百分之几；说不出为 0
	SharePct int `json:"sharePct"`
	// Callers 看得到几个服务在调它（含这一个），Worse 其中几个这时候也变慢或失败了
	Callers int `json:"callers"`
	Worse   int `json:"worse"`
}

// Key 哪一处
func (b *DependencyBlame) Key() string { return b.Kind + "|" + b.Name }

// OnlyCaller 只看得到这一个调用方：可能是那一处慢，也可能是它自己的查询
func (b *DependencyBlame) OnlyCaller() bool { return b.Callers <= 1 }

// EntityKey 那一处的实体键
func (b *DependencyBlame) EntityKey() string { return EntityKey("", b.Kind, b.Name) }
