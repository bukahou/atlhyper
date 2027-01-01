package alert

import (
	"cmp"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// party_text.go 一个原因弄坏一片的几种合成的那一条：真的坏了的各处逐个写出名字与毛病

// GroupParty 真的坏了的一处：一个应用（工作负载或服务，同一个应用的几起算一处）
type GroupParty struct {
	Subject string        `json:"subject"` // 实体键
	Trouble aiops.Trouble `json:"trouble,omitempty"`
	// Good 已经好了；Added 说过之后才牵连进来的
	Good  bool `json:"good,omitempty"`
	Added bool `json:"added,omitempty"`
}

// GroupCall 共同的数据库、外部地址现在怎样（调用它的一侧记的）
type GroupCall struct {
	Failing bool    `json:"failing,omitempty"`
	Now     float64 `json:"now"`
	Usual   float64 `json:"usual"`
}

const (
	namesListed = 5  // 第一行最多写几个名字
	hostsListed = 3  // 标题已经写了几个网址打不开时，写几个网址
	namesInBody = 20 // 下面逐个列的，同一类毛病最多几个
)

// oneCause 是不是一个原因弄坏一片的几种
func (g *GroupFacts) oneCause() bool {
	return g != nil && (g.Check == CoGroupCheckTogether || g.Check == CoGroupCheckEntry || g.Check == CoGroupCheckDependency)
}

// filled 以前落库的只有前几个对象：当成几处、不知道是什么毛病
func (g *GroupFacts) filled() *GroupFacts {
	if len(g.Parties)+len(g.Hosts)+len(g.HostsBack) > 0 {
		return g
	}
	out := *g
	out.Parties, out.Alike = make([]GroupParty, len(g.Targets)), true
	for i, target := range g.Targets {
		out.Parties[i].Subject = target
	}
	return &out
}

// PartiesText 逐个写全名与各是什么毛病：「Deployment crm/contacts、Deployment pay/billing 没就绪，shop.example.com 从外面打不开」；不是这几种为空串
func (f *SummaryFacts) PartiesText(c *wording.Copy) string {
	if f == nil || !f.Group.oneCause() || len(f.Group.Parties)+len(f.Group.Hosts)+len(f.Group.HostsBack) == 0 {
		return ""
	}
	full := func(subject string) string { return aiops.DescribeEntityIn(c, subject) }
	all := slices.Clone(f.Group.Parties)
	for _, host := range f.Group.Hosts {
		all = append(all, GroupParty{Subject: host, Trouble: aiops.TroubleUnreachable})
	}
	for _, host := range f.Group.HostsBack {
		all = append(all, GroupParty{Subject: host, Good: true})
	}
	if f.Code == SummaryGroupRecovered { // 都好了：只写是哪几个
		names := make([]string, len(all))
		for i, p := range all {
			names[i] = full(p.Subject)
		}
		return listed(c, names, namesInBody)
	}
	back := make([]string, 0, len(all))
	for _, p := range all {
		if p.Good {
			back = append(back, full(p.Subject))
		}
	}
	bad := slices.DeleteFunc(all, func(p GroupParty) bool { return p.Good })
	text := troublesBy(c, bad, full, namesInBody*len(aiops.Troubles), namesInBody)
	if len(back) > 0 {
		text = joinTroubles(c, text, wording.Fill(c.OneCause.Back, "names", listed(c, back, namesInBody)))
	}
	return text
}

// NewlyJoined 说的是又牵连进来了几处
func (f *SummaryFacts) NewlyJoined() bool {
	return f != nil && f.Code == SummaryGroup && f.Group.oneCause() && slices.ContainsFunc(f.Group.Parties, func(p GroupParty) bool { return p.Added })
}

// SaysWho 这一句自己已经写了说的是谁：前面不再写主体
func (f *SummaryFacts) SaysWho() bool {
	return f != nil && f.Group.oneCause() && (f.Code == SummaryGroupRecovered || f.Code == SummaryGroup && f.Group.left())
}

// left 有的好了、有的还没好，说的是还剩谁
func (g *GroupFacts) left() bool { return g.Recovered > 0 }

// oneCauseText 还在坏的那一句：各是什么毛病；是不是同一个原因。span 已经多久（说还剩谁的时候写）
func (f *SummaryFacts) oneCauseText(c *wording.Copy, span string) string {
	g, t := f.Group.filled(), &c.OneCause
	bad := slices.DeleteFunc(slices.Clone(g.Parties), func(p GroupParty) bool { return p.Good })
	if len(bad)+len(g.Hosts) == 0 { // 都在好了、还没确认的那几分钟：照原来的写
		bad = g.Parties
	}
	if g.left() {
		list := cmp.Or(troublesText(c, bad), hostsText(c, g.Hosts, len(g.Hosts)))
		return wording.Fill(t.Left, "list", list, "n", g.Recovered, "span", span)
	}
	what := joinTroubles(c, troublesText(c, bad), hostsText(c, g.Hosts, len(g.Hosts)))
	if added := slices.DeleteFunc(slices.Clone(bad), func(p GroupParty) bool { return !p.Added }); len(added) > 0 && len(added) < len(bad) {
		before := slices.DeleteFunc(slices.Clone(bad), func(p GroupParty) bool { return p.Added })
		what = wording.Fill(t.Joined, "list", troublesText(c, added), "before", namesText(c, subjectsOf(before), subjectsOf(bad)))
	}
	if good := slices.DeleteFunc(slices.Clone(g.Parties), func(p GroupParty) bool { return !p.Good }); len(good) > 0 && len(good) < len(g.Parties) { // 第一次说的时候已经好了的：算在几个里，也写是谁
		what = joinTroubles(c, what, wording.Fill(t.Back, "names", namesText(c, subjectsOf(good), subjectsOf(g.Parties))))
	}
	switch g.Check {
	case CoGroupCheckEntry: // 标题里已经写了哪个组件断了、几个网址打不开
		others := slices.DeleteFunc(slices.Clone(bad), func(p GroupParty) bool {
			ns, _, name := aiops.SplitEntityKey(p.Subject)
			return g.Shared != nil && ns == g.Shared.Namespace && name == g.Shared.Name && (p.Trouble == "" || p.Trouble == aiops.TroubleDown)
		})
		return joinTroubles(c, troublesText(c, others), listed(c, g.Hosts, hostsListed))
	case CoGroupCheckDependency:
		if g.Call == nil {
			return what
		}
		sentence, unit := t.CallsSlow, aiops.UsualAverageMs
		if g.Call.Failing {
			sentence, unit = t.CallsFail, aiops.UsualPercent
		}
		return wording.Fill(sentence, "now", unit.AmountIn(c, g.Call.Now), "usual", unit.AmountIn(c, g.Call.Usual)) + c.Words.ClauseSeparator + what
	}
	guess, shared := t.Probably, t.ProbablyShared
	if !g.Alike {
		guess, shared = t.Perhaps, t.PerhapsShared
	}
	if g.Shared != nil {
		guess = wording.Fill(shared, "shared", wording.Fill(t.Shared[g.Shared.Kind], "name", g.Shared.Title()))
	}
	return what + c.Words.ClauseSeparator + guess
}

// oneCauseOver 都好了的那一句：哪几个、一共坏了多久
func (f *SummaryFacts) oneCauseOver(c *wording.Copy) string {
	g, t := f.Group.filled(), &c.OneCause
	object, sentence := "", t.OverTogether
	over := slices.DeleteFunc(subjectsOf(g.Parties), func(subject string) bool { // 同一个应用后面写着还没好的，这里不说它好了
		return slices.ContainsFunc(f.Left, func(left string) bool { return aiops.AppKey(left) == aiops.AppKey(subject) })
	})
	if len(over) == 0 {
		over = subjectsOf(g.Parties)
	}
	n, names, hosts := len(over), namesText(c, over, nil), slices.Concat(g.Hosts, g.HostsBack)
	switch {
	case g.Check == CoGroupCheckEntry && g.Shared != nil:
		object, sentence, n = sharedText(c, g.Shared), t.OverEntry, len(hosts)
	case g.Check == CoGroupCheckDependency && g.Shared != nil:
		object, sentence = sharedText(c, g.Shared), t.OverDependency
	case n == 0:
		n, names = len(hosts), namesText(c, hosts, nil)
	}
	return wording.Fill(sentence, "object", object, "n", n, "names", names, "span", f.lasted(c))
}

// sharedText 共同的那一处：「数据库 mysql:orders」「Deployment edge/tunnel」
func sharedText(c *wording.Copy, s *aiops.SharedObject) string {
	if s.Kind == aiops.SharedDatabase || s.Kind == aiops.SharedExternal {
		return aiops.DescribeEntityIn(c, aiops.EntityKey("", s.Kind, s.Title()))
	}
	return aiops.DescribeEntityIn(c, aiops.EntityKey(s.Namespace, s.Kind, s.Name))
}

func subjectsOf(parties []GroupParty) []string {
	out := make([]string, len(parties))
	for i, p := range parties {
		out[i] = p.Subject
	}
	return out
}

// troublesText 「contacts、gallery 没就绪，catalog 内存超限被终止」：毛病相同的写在一起，名字太多的写「等 n 个」
func troublesText(c *wording.Copy, parties []GroupParty) string {
	all := subjectsOf(parties)
	return troublesBy(c, parties, func(subject string) string { return shortName(c, subject, all) }, namesListed, namesListed)
}

// troublesBy 按毛病分开写，一共最多写 room 个名字，同一类最多 most 个
func troublesBy(c *wording.Copy, parties []GroupParty, name func(string) string, room, most int) string {
	by := map[aiops.Trouble][]string{}
	var order []aiops.Trouble
	for _, p := range parties {
		if by[p.Trouble] == nil {
			order = append(order, p.Trouble)
		}
		by[p.Trouble] = append(by[p.Trouble], name(p.Subject))
	}
	texts := make([]string, len(order))
	for i, trouble := range order {
		show := max(1, min(len(by[trouble]), most, room-(len(order)-1-i))) // 后面的每一类至少写一个
		room -= show
		names, sentence := listed(c, by[trouble], show), c.OneCause.Trouble[string(trouble)]
		if len(by[trouble]) > show && c.Language != wording.English { // 「等 6 个没就绪」：前面不是英文名字，不空格
			sentence = strings.Replace(sentence, "{names} ", "{names}", 1)
		}
		texts[i] = wording.Fill(sentence, "names", names)
	}
	return joinTroubles(c, texts...)
}

func joinTroubles(c *wording.Copy, texts ...string) string {
	return strings.Join(slices.DeleteFunc(texts, func(s string) bool { return s == "" }), c.OneCause.Between)
}

// hostsText 从外面打不开的网址：两个以内写名字，再多写一个加「等 n 个」
func hostsText(c *wording.Copy, hosts []string, n int) string {
	switch {
	case n == 0:
		return ""
	case n <= 2:
		return wording.Fill(c.OneCause.Trouble[string(aiops.TroubleUnreachable)], "names", strings.Join(hosts, c.Words.ListSeparator))
	}
	return wording.Fill(c.OneCause.Hosts, "host", hosts[0], "n", n)
}

// namesText 几个名字；all 是同一句里另外还写到的（重名的带上命名空间），nil = 就是这几个
func namesText(c *wording.Copy, subjects, all []string) string {
	if all == nil {
		all = subjects
	}
	names := make([]string, len(subjects))
	for i, s := range subjects {
		names[i] = shortName(c, s, all)
	}
	return listed(c, names, namesListed)
}

func listed(c *wording.Copy, names []string, show int) string {
	text := strings.Join(names[:min(show, len(names))], c.Words.ListSeparator)
	if len(names) > show {
		return wording.Fill(c.OneCause.Listed, "list", text, "n", len(names))
	}
	return text
}

// shortName 只写名字；同一句里另一个命名空间也有同名的，带上命名空间。不是实体键的（域名）原样
func shortName(c *wording.Copy, subject string, all []string) string {
	ns, typ, name := aiops.SplitEntityKey(subject)
	if typ == "" || aiops.IsClusterLogs(subject) || ns == "" {
		return aiops.DescribeEntityIn(c, subject)
	}
	for _, other := range all {
		if otherNS, _, otherName := aiops.SplitEntityKey(other); otherName == name && otherNS != ns {
			return ns + "/" + name
		}
	}
	return name
}
