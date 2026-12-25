package atlhyper_master_v2

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 放完之后，把平台做的事整理成按起、按条的样子，给判定用

// pastIncident 一起事件的经过
type pastIncident struct {
	id, subject string
	// name 主体的名字：服务、节点、定时任务；整个集群的错误日志为 logs
	name     string
	opened   time.Time
	expected bool
	steps    []aiops.IncidentTransition // at 与 when 一一对应
	when     []time.Time
}

// severityAt 到这一刻为止升到过哪一档
func (inc *pastIncident) severityAt(at time.Time) (worst string) {
	for i, step := range inc.steps {
		if inc.when[i].After(at) {
			break
		}
		if severityRank[step.Severity] > severityRank[worst] {
			worst = step.Severity
		}
	}
	return worst
}

var severityRank = map[string]int{"": 0, "low": 1, "medium": 2, "high": 3, "critical": 4}

// goingAt 这一刻是不是还在进行（开了、没写成已恢复、没关）
func (inc *pastIncident) goingAt(at time.Time) (going bool) {
	for i, step := range inc.steps {
		if inc.when[i].After(at) {
			break
		}
		switch step.Kind {
		case aiops.TransitionCreated, aiops.TransitionRecurred:
			going = true
		case aiops.TransitionRecoveryStarted, aiops.TransitionClosed, aiops.TransitionClosedStale:
			going = false
		}
	}
	return going
}

// goingSince [from, to) 里最早什么时候当故障开着（接着原来那一起又出的也算）；一直没有为零
func (inc *pastIncident) goingSince(from, to time.Time) time.Time {
	at := inc.faultAt()
	if at.IsZero() || !at.Before(to) {
		return time.Time{}
	}
	if at = maxTime(at, from); inc.goingAt(at) {
		return at
	}
	for i, step := range inc.steps {
		if step.Kind == aiops.TransitionRecurred && !inc.when[i].Before(at) && inc.when[i].Before(to) {
			return inc.when[i]
		}
	}
	return time.Time{}
}

// faultAt 从什么时候起当故障管（计划内的从转成故障起；一直没转为零）
func (inc *pastIncident) faultAt() time.Time {
	if !inc.expected {
		return inc.opened
	}
	for i, step := range inc.steps {
		if step.Kind == aiops.TransitionExpectedOverdue {
			return inc.when[i]
		}
	}
	return time.Time{}
}

// told 一条通知里的一项（几件事合成一条的，一件一项）
type told struct {
	at time.Time
	// message 第几条
	message int
	title   string
	text    string
	names   []string // 标题里写到的名字
	all     []string // 整项里写到的名字
	// recovered 是恢复通知；incident 说的是哪一起
	recovered bool
	incident  string
	// started / lasted 正文里写的开始时刻与持续时间（没写为零）
	started time.Time
	lasted  time.Duration
}

type joinStep struct {
	at       time.Time
	id, with string
}

// randomHistory 平台做的事
type randomHistory struct {
	incidents []*pastIncident
	told      []told
	links     []joinStep // 归到谁下面；with 空 = 解除
	groups    []joinStep
	messages  int
}

var (
	incidentURL  = regexp.MustCompile(`/incidents/([\w-]+)`)
	startedText  = regexp.MustCompile(`开始时间:\*? (\d{4}-\d\d-\d\d \d\d:\d\d:\d\d) UTC`)
	lastedText   = regexp.MustCompile(`持续时间:\*? (?:(\d+) 天 ?)?(?:(\d+) 小时 ?)?(?:(\d+) 分钟)?`)
	failingText  = regexp.MustCompile(`错误率 (\d+(?:\.\d+)?)%`)
	latencyText  = regexp.MustCompile(`P95 (\d+(?:\.\d+)?) ?(毫秒|秒|ms|s)`)
	recoveredHas = "变化:* 恢复"
)

// nameOf 主体键 → 名字
func nameOf(subject string) string {
	if strings.HasPrefix(subject, "_cluster/logs") {
		return "logs"
	}
	parts := strings.Split(plainSubject(subject), "/")
	return parts[len(parts)-1]
}

func newRandomHistory(plan *randomPlan, lines []flowLine) *randomHistory {
	h := &randomHistory{}
	byID := map[string]*pastIncident{}
	names := plan.names()
	for _, l := range lines {
		switch d := l.detail.(type) {
		case aiops.IncidentLink:
			h.links = append(h.links, joinStep{l.at, d.IncidentID, d.RootIncidentID})
		case aiops.IncidentCoGroupMember:
			if !d.Closed {
				h.groups = append(h.groups, joinStep{l.at, d.IncidentID, d.GroupID})
			}
		case aiops.IncidentTransition:
			inc := byID[d.IncidentID]
			if inc == nil {
				inc = &pastIncident{id: d.IncidentID, subject: d.SubjectKey, name: nameOf(d.SubjectKey), opened: l.at, expected: d.Expected != nil}
				byID[d.IncidentID] = inc
				h.incidents = append(h.incidents, inc)
			}
			inc.steps, inc.when = append(inc.steps, d), append(inc.when, l.at)
		}
		if l.what == "notify" {
			h.messages++
			h.told = append(h.told, splitMessage(fmt.Sprint(l.detail), l.at, h.messages, names)...)
		}
	}
	slices.SortStableFunc(h.incidents, func(a, b *pastIncident) int {
		if c := a.opened.Compare(b.opened); c != 0 {
			return c
		}
		return strings.Compare(a.subject, b.subject)
	})
	return h
}

// names 剧本里会出现的名字
func (plan *randomPlan) names() []string {
	names := []string{"newcomer"}
	for _, a := range plan.apps {
		names = append(names, a.name)
	}
	for i := range plan.nodes + plan.west {
		names = append(names, randomNode(i))
	}
	for _, c := range plan.crons {
		names = append(names, c.name)
	}
	return names
}

func mentioned(text string, names []string) (found []string) {
	for _, name := range names {
		if strings.Contains(text, name) {
			found = append(found, name)
		}
	}
	if strings.Contains(text, "logs global") || strings.Contains(text, "错误日志激增") {
		found = append(found, "logs")
	}
	return found
}

// splitMessage 一条消息拆成一项一项
func splitMessage(text string, at time.Time, message int, names []string) (items []told) {
	pieces := strings.Split(text, "\n• ")
	if len(pieces) > 1 {
		pieces = pieces[1:]
	}
	for _, piece := range pieces {
		title, _, _ := strings.Cut(strings.TrimSpace(piece), "\n")
		item := told{at: at, message: message, title: strings.Trim(title, "* "), text: piece, names: mentioned(title, names), all: mentioned(piece, names),
			recovered: strings.Contains(piece, recoveredHas) || strings.Contains(piece, "变化: 恢复")}
		if m := incidentURL.FindStringSubmatch(piece); m != nil {
			item.incident = m[1]
		}
		if m := startedText.FindStringSubmatch(piece); m != nil {
			item.started, _ = time.Parse(time.DateTime, m[1])
		}
		if m := lastedText.FindStringSubmatch(piece); m != nil {
			var days, hours, minutes int
			fmt.Sscan(m[1], &days)
			fmt.Sscan(m[2], &hours)
			fmt.Sscan(m[3], &minutes)
			item.lasted = time.Duration(days*24+hours)*time.Hour + time.Duration(minutes)*time.Minute
		}
		items = append(items, item)
	}
	return items
}

// partyAt 这一刻各起连成了几团：事件号 → 团（团里最小的编号）；roots 事件号 → 顺着归属走到的源头
func (h *randomHistory) partyAt(at time.Time) (party, roots map[string]string) {
	under, group := map[string]string{}, map[string]string{}
	for _, l := range h.links {
		if inc := h.incident(l.id); l.with == "" && inc != nil && !inc.goingAt(l.at) {
			continue // 好了之后才解除的：开着的时候一直归在一起
		}
		if !l.at.After(at) {
			under[l.id] = l.with
		}
	}
	for _, g := range h.groups {
		if !g.at.After(at) {
			group[g.id] = g.with
		}
	}
	party, roots = map[string]string{}, map[string]string{}
	for _, inc := range h.incidents {
		party[inc.id], roots[inc.id] = inc.id, inc.id
		for range 10 {
			if up := under[roots[inc.id]]; up != "" {
				roots[inc.id] = up
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for id := range party {
			for _, other := range []string{under[id], group[id]} {
				if _, known := party[other]; !known || party[id] == party[other] {
					continue
				}
				least := min(party[id], party[other])
				party[id], party[other], changed = least, least, true
			}
		}
	}
	return party, roots
}

// sameGroup 直接编在同一组里（同一次发布、同一台节点……），不算经过第三起连起来的
func (h *randomHistory) sameGroup(a, b string) bool {
	with := map[string]string{}
	for _, g := range h.groups {
		with[g.id] = g.with
	}
	return with[a] != "" && with[a] == with[b]
}

func (h *randomHistory) incident(id string) *pastIncident {
	if i := slices.IndexFunc(h.incidents, func(inc *pastIncident) bool { return inc.id == id }); i >= 0 {
		return h.incidents[i]
	}
	return nil
}

// playedText 全部经过写成一段文字：同一个剧本放两次应逐字相同。事件号按开的先后编，同一轮里几起谁先谁后不定，换成主体
func playedText(broke time.Time, lines []flowLine) string {
	list := make([]string, 0, len(lines))
	for _, l := range lines {
		text := ""
		switch d := l.detail.(type) {
		case aiops.IncidentTransition:
			text = fmt.Sprintf("%s→%s %s %.3f %.3f %s", d.FromState, d.ToState, d.Severity, d.RFinal, d.PeakRisk, spanText(d.EpisodeStartedAt.Sub(broke)))
		case aiops.IncidentLink:
			text = fmt.Sprintf("%s %v %d 步", d.Subject, d.RootIncidentID == "", len(d.Path))
		case aiops.IncidentCoGroupMember:
			text = d.Subject + " " + d.Rule
		default:
			if l.what != "notify" {
				continue
			}
			text = incidentURL.ReplaceAllString(fmt.Sprint(l.detail), "")
		}
		list = append(list, fmt.Sprintf("%s %s %s\n", l.at.UTC().Format(time.DateTime), l.what, text))
	}
	slices.Sort(list)
	return strings.Join(list, "")
}
