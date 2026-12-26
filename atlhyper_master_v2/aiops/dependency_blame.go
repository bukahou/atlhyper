package aiops

import (
	"encoding/json"
	"time"
)

// DependencyBlame 一起事件多出来的时间或失败，大半花在同一个数据库、集群外面的地址上，而它平时不是这样：源头是那一处。
// 那一处自己没有单独的检测，按调用它的一侧记的算
type DependencyBlame struct {
	// Kind SharedDatabase / SharedExternal；Name 数据库是「种类:库名」（没有库名的只有种类），外部地址是主机名
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Address 数据库在哪个地址：没有库名、或同名的不止一处时才写，只看名字分不出是哪一个；其余为空串
	Address string `json:"address"`
	// Place 认同一处用的（blame.Place）：名字相同、地址不同的是两处。只存库，不出接口；以前存下的没有
	Place string `json:"-"`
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

// Key 哪一处：两起的相同才是同一处
func (b *DependencyBlame) Key() string { return b.Kind + "|" + b.Name + "|" + b.Place }

// OnlyCaller 只看得到这一个调用方：可能是那一处慢，也可能是它自己的查询
func (b *DependencyBlame) OnlyCaller() bool { return b.Callers <= 1 }

// Shared 那一处，写成几起共同的源头
func (b *DependencyBlame) Shared() *SharedObject {
	return &SharedObject{Kind: b.Kind, Name: b.Name, Address: b.Address, Source: true}
}

// EntityKey 那一处的实体键（写进通知的用，名字带上要写的地址）
func (b *DependencyBlame) EntityKey() string { return EntityKey("", b.Kind, b.Shared().Title()) }

// storedBlame 存库的样子：比给接口的多一样 Place
type storedBlame struct {
	*DependencyBlame
	Place string `json:"place,omitempty"`
}

// Stored 存进库里的 JSON
func (b *DependencyBlame) Stored() (string, error) {
	raw, err := json.Marshal(storedBlame{b, b.Place})
	return string(raw), err
}

// ParseBlame 读回存下的；没有、读不了为 nil
func ParseBlame(raw string) *DependencyBlame {
	if raw == "" {
		return nil
	}
	s := storedBlame{DependencyBlame: &DependencyBlame{}}
	if json.Unmarshal([]byte(raw), &s) != nil || s.Name == "" {
		return nil
	}
	s.DependencyBlame.Place = s.Place
	return s.DependencyBlame
}
