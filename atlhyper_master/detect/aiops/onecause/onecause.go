// Package onecause 一个原因弄坏一片：依赖关系连不上、也不是同一条检测开的几起，怎么看出是同一件事。
//
// 先按已经知道的归好（挂在同一个源头下面的、已经在同一组的、说的是同一个对象的，算一处），再看剩下的这几处：
//   - 从外面进来都要经过的那个组件坏了，同一时刻有几个入口打不开：一件，源头是那个组件
//   - 本来互不相干的 MinPlaces 处以上，真的坏起的时刻相差不超过 SameMinute：一件，源头还不知道
//
// 宁可分开也不错合：自己有说得清的原因的（刚发布过、计划内的、节点出了事，内存到了上限、镜像拉不下来、配置有误……）、平时就常常坏的，都不拿来凑数，也不合进来。
// 好几处都是同一样说得清的原因（一起拉不到镜像）除外：那多半是同一件事。
//
// 纯函数：输入只有现在开着的事件，查库的两项（刚发布过没有、平时常不常坏）只在凑得够数时才问
package onecause

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	// SameMinute 真的坏起的时刻相差不超过这么久，算同一刻：就绪检查要连着几次不过、外部探测一分钟才一次，同一个原因弄坏的也会差上一分多钟
	SameMinute = time.Duration(model.TogetherWindowSeconds) * time.Second
	// MinPlaces 至少这么多处。两处同时坏是常事：随机放的一百个集群、八百六十多个小时里，互不相干的两处在两分钟里一起坏过十二次，三处的一次都没有
	MinPlaces = model.TogetherMinPlaces
	// MinEntries 组件坏了，至少这么多个入口同时打不开才算是它断了路；只有一个的照旧各归各的
	MinEntries = model.EntryGroupMinEntries
	// entryWithin 组件与入口坏起的时刻相差多久以内
	entryWithin = 3 * time.Minute
	// nodeBefore、nodeAfter 坏起之前、之后这么久里有节点出事或在腾空的，不当作原因不明的一片：多半是节点带的，照节点那一种归
	nodeBefore, nodeAfter = 10 * time.Minute, 5 * time.Minute
	// formsWithin 坏起之后这么久还没合成的，不再合：早就各说各的了
	formsWithin = 30 * time.Minute
	// releasedTogether 几个工作负载的发布相差不超过这么久，算一起发的
	releasedTogether = time.Minute
	// dependencyWithin 被同一处拖坏的几起，坏起的时刻相差多久以内：各服务请求多少不同，看出从哪一分钟坏起会差几分钟
	dependencyWithin = 5 * time.Minute
	// companyWithin 坏起之后这么久里还可能看出别处也是那时候坏的：一起坏的最多差 SameMinute，看出来还要两三分钟
	companyWithin = 5 * time.Minute
	// logsLate 全集群的错误日志变多晚这么久以内的，也是跟着这一片来的
	logsLate = 5 * time.Minute
)

// Incident 一起开着的事件
type Incident struct {
	ID, Subject string
	// Object 说的是哪个对象：服务、入口取它背后的工作负载，认不出的就是主体自己。同一个对象的几起算一处
	Object string
	// StartedAt 真的坏起的时刻
	StartedAt time.Time
	// Root 挂在哪一起下面；Group、Kind 现在在哪一组、是哪一种组（model.CoGroupKind*）。没有为空
	Root, Group, Kind string
	// Host 从外面打不开的是哪个域名；别的为空
	Host string
	// Blamed 多出来的时间或失败都花在哪一个数据库、外部地址上（aiops.DependencyBlame.Key）；看不出为空。挂在别人下面、自己也在调那一处的也写
	Blamed string
	// Trouble 坏成什么样；不知道为空
	Trouble aiops.Trouble
	// Down 工作负载自己断着副本：挂在别人下面也是真的坏了，不只是跟着慢、跟着错
	Down bool
	// Unreachable 从外面打不开的入口；Node 主体是节点；Logs 全集群的错误日志
	Unreachable, Node, Logs bool
	// Slight 轻的（低）：不拿来凑数，凑够了跟着合进来
	Slight bool
	// Planned 计划内的中断：从不合
	Planned bool
	// Vague 坏起的时刻说不准（主控刚开始看这个集群时就已经坏着的）：不拿来凑数，也不合
	Vague bool
}

// Around 要问别处才知道的
type Around struct {
	// Through 从外面进来到这个域名，经不经过 object 这个组件（声明过的，或路由挂的网关背后的工作负载）
	Through func(object, host string) bool
	// ReleasedAt 它坏起之前不久自己刚发布过的时刻：有自己的原因。没有为零
	ReleasedAt func(Incident) time.Time
	// Often 它平时就常常坏：正好赶在一起说明不了什么
	Often func(Incident) bool
	// NodeMoved [from, to] 里有没有节点开始不就绪、被封锁、标出压力的（不一定已经开了事件）
	NodeMoved func(from, to time.Time) bool
}

// Group 该合成的一件：编号（代表那一起）、哪一种、该在里面的全部几起
type Group struct {
	ID, Kind string
	// Component 共同的入口：那个组件（主体键）；Blamed 共同的数据库、外部地址是哪一处。别的为空
	Component, Blamed string
	Members           []string
}

// Decide 现在开着的这些里，哪几处该合成一件。已经合好、没有变化的也照样给出（调用方只落变了的）
func Decide(open []Incident, around Around, now time.Time) []Group {
	places := placesOf(open)
	var out []Group
	taken := map[*place]bool{}
	for _, p := range places {
		if taken[p] {
			continue
		}
		g, with := entryGroup(p, places, around)
		if g == nil {
			g, with = dependencyGroup(p, places)
		}
		if g != nil {
			if whole := sameMinuteWith(with, places, around, now); whole != nil { // 不止这几处：一起坏的还有别的
				g.Kind, g.Component, g.Blamed, with = model.CoGroupKindTogether, "", "", whole
				g.Members = membersOf(whole, *g)
			}
			for _, one := range with {
				taken[one] = true
			}
			out = append(out, *g)
		}
	}
	left := slices.DeleteFunc(places, func(p *place) bool { return taken[p] })
	for _, p := range left {
		if taken[p] {
			continue
		}
		whole := sameMinuteWith([]*place{p}, left, around, now)
		if whole == nil {
			continue
		}
		for _, one := range whole {
			taken[one] = true
		}
		out = append(out, Group{ID: representative(whole), Kind: model.CoGroupKindTogether})
		out[len(out)-1].Members = membersOf(whole, out[len(out)-1])
	}
	return out
}

// entryGroup p 是从外面进来都要经过的组件、同一时刻有几个入口打不开时，它们合成的一件与包含的几处；不是为 nil
func entryGroup(p *place, places []*place, around Around) (*Group, []*place) {
	if p.settled() || p.onlyEntries() {
		return nil, nil
	}
	var component *Incident
	var with []*place
	for _, top := range p.tops {
		if top.Unreachable || top.Logs {
			continue
		}
		through, entries := func(inc *Incident) bool { return inc.Unreachable && around.Through(top.Object, inc.Host) }, 0
		for _, inc := range p.tops {
			if through(inc) {
				entries++
			}
		}
		found := []*place{p}
		for _, other := range places {
			if other != p && other.onlyEntries() && !other.settled() && other.from.Sub(top.StartedAt).Abs() <= entryWithin && slices.ContainsFunc(other.tops, through) {
				found, entries = append(found, other), entries+len(other.tops)
			}
		}
		if entries >= MinEntries {
			component, with = top, found
			break
		}
	}
	if component == nil {
		return nil, nil
	}
	id, _ := p.group(model.CoGroupKindEntry, model.CoGroupKindTogether)
	if !p.running(id) {
		id = component.ID
	}
	g := Group{ID: id, Kind: model.CoGroupKindEntry, Component: component.Object}
	g.Members = membersOf(with, g)
	return &g, with
}

// blamed 这一处最上面的几起都说的是哪一处数据库、外部地址；没说、说的不同为空
func (p *place) blamed() string {
	found := p.tops[0].Blamed
	for _, inc := range p.tops {
		if inc.Blamed != found && !inc.Unreachable && !inc.Logs {
			return ""
		}
	}
	return found
}

// dependencyGroup p 与别的几处都是同一个数据库、外部地址带的，坏起的时刻差不多：合成的一件与包含的几处；不是为 nil
func dependencyGroup(p *place, places []*place) (*Group, []*place) {
	blamed := p.blamed()
	if blamed == "" || p.settled() {
		return nil, nil
	}
	with := []*place{p}
	for _, other := range places {
		if other != p && other.blamed() == blamed && !other.settled() && other.from.Sub(p.from).Abs() <= dependencyWithin {
			with = append(with, other)
		}
	}
	id, kind := p.group(model.CoGroupKindDependency, model.CoGroupKindTogether)
	if len(with) < 2 && kind != model.CoGroupKindDependency {
		return nil, nil
	}
	if !p.running(id) {
		id = p.tops[0].ID
	}
	g := Group{ID: id, Kind: model.CoGroupKindDependency, Blamed: blamed}
	g.Members = membersOf(with, g)
	return &g, with
}

// representative 合成的一件由谁代表：已经合过的照旧；不然取不是入口的里最早坏起的（入口打不开是结果，不是原因）
func representative(whole []*place) string {
	for _, p := range whole {
		if id, _ := p.group(model.CoGroupKindTogether, model.CoGroupKindEntry, model.CoGroupKindDependency); id != "" && p.running(id) {
			return id
		}
	}
	var tops []*Incident
	for _, p := range whole {
		tops = append(tops, p.tops...)
	}
	rank := func(inc *Incident) int {
		switch {
		case inc.Logs:
			return 2
		case inc.Unreachable:
			return 1
		}
		return 0
	}
	return slices.MinFunc(tops, func(a, b *Incident) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.ID, b.ID))
	}).ID
}

// membersOf 这一件里该有的几起，按坏起的先后：各处最上面的，与挂在它们下面、自己也真的坏了的。
// 同一处里很久之后才坏的不算（同一个对象后来又出了别的事），已经在这一件里的照旧
func membersOf(places []*place, g Group) []string {
	var found []*Incident
	for _, p := range places {
		for _, inc := range p.all {
			if !slices.Contains(p.tops, inc) && !p.brokenItself(inc, g) {
				continue
			}
			if late := inc.StartedAt.Sub(p.from); inc.Group == g.ID || late <= entryWithin || inc.Logs && late <= logsLate {
				found = append(found, inc)
			}
		}
	}
	slices.SortStableFunc(found, func(a, b *Incident) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.ID, b.ID))
	})
	ids := make([]string, len(found))
	for i, inc := range found {
		ids[i] = inc.ID
	}
	return ids
}

// brokenItself 挂在别人下面的这一起自己也坏着，不只是跟着受影响：副本自己断了，或自己也在调坏了的那个数据库、外部地址
func (p *place) brokenItself(inc *Incident, g Group) bool {
	if inc.Planned || inc.Vague || inc.Slight || inc.Unreachable || inc.Logs {
		return false
	}
	switch g.Kind {
	case model.CoGroupKindDependency:
		return inc.Blamed == g.Blamed
	case model.CoGroupKindTogether:
		return inc.Down || inc.Blamed != "" && inc.Blamed == p.blamed()
	}
	return false
}

// Company 还没合成、可是有别处也是这时候坏的几起：事件号 → 等到什么时候。自动调查先等一等，看会不会凑够数
func Company(open []Incident, now time.Time) map[string]time.Time {
	places := placesOf(open)
	out := map[string]time.Time{}
	for _, p := range places {
		id, _ := p.group(model.CoGroupKindTogether, model.CoGroupKindEntry)
		until := p.from.Add(companyWithin)
		if id != "" || !p.counts() || !now.Before(until) {
			continue
		}
		if slices.ContainsFunc(places, func(other *place) bool {
			return other != p && other.counts() && other.from.Sub(p.from).Abs() <= SameMinute
		}) {
			for _, inc := range p.all {
				out[inc.ID] = until
			}
		}
	}
	return out
}
