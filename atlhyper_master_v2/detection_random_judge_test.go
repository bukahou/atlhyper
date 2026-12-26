package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 按真相判平台做的事里有没有不该有的表现（门槛在 detection_random_limits_test.go）

// finding 一处不该有的表现；about 说的是谁
type finding struct {
	wrong, about string
	at           time.Duration // 从平时放完算起
	detail       string
}

func (f finding) says(words string) bool {
	about, _, _ := strings.Cut(f.detail, "；前后")
	return strings.Contains(f.wrong+" "+f.about+" "+about, words)
}

// randomVerdict 一个种子判出来的
type randomVerdict struct {
	findings []finding
	unclear  map[string]int
	// faults 安排了几件故障；obvious 其中明显的有几处
	faults, obvious, incidents, messages int
	idle                                 []string       // 没再坏却说复发的（看细节用）
	claims                               map[string]int // 20001 号起另外数的
}

func (v *randomVerdict) kinds() (kinds []string) {
	for _, f := range v.findings {
		kinds = append(kinds, f.wrong)
	}
	slices.Sort(kinds)
	return slices.Compact(kinds)
}

type randomJudge struct {
	t *randomTruth
	h *randomHistory
	v *randomVerdict
}

func judgeRandom(t *randomTruth, h *randomHistory) *randomVerdict {
	j := &randomJudge{t, h, &randomVerdict{unclear: map[string]int{}, incidents: len(h.incidents), messages: h.messages}}
	for _, inc := range h.incidents {
		j.judgeOpened(inc)
		j.judgeCleared(inc)
	}
	j.judgeStrayNotices()
	for _, e := range t.events {
		if !e.fault() {
			continue
		}
		j.v.faults++
		j.judgeNoticed(e)
		j.judgeGrouped(e)
		j.judgeTexts(e)
	}
	j.judgeMerged()
	j.judgeMore()
	return j.v
}

func (j *randomJudge) wrong(kind, about string, at time.Time, format string, args ...any) {
	j.v.findings = append(j.v.findings, finding{kind, about, at.Sub(j.t.broke), fmt.Sprintf(format, args...)})
}

// own 坏的就是它们：名字
func (e *liveEvent) own(t *randomTruth) []string {
	switch {
	case e.is(faultOutside):
		var hosted []string
		for _, a := range t.plan.apps {
			if a.host != "" {
				hosted = append(hosted, a.name)
			}
		}
		return hosted
	case e.is(faultLogs):
		return []string{e.target, "logs"}
	case e.dep != "":
		return slices.Clone(e.also)
	}
	return append([]string{e.target}, e.also...)
}

// reach 会受它牵连的全部名字：上游跟着失败、变慢，下游少了请求，集群的错误日志变多，节点上的各个服务
func (e *liveEvent) reach(t *randomTruth) []string {
	first := e.own(t)
	if e.onNode() {
		first = append(slices.Clone(first), t.nodes[e.target]...)
	}
	all := append(slices.Clone(first), "logs")
	for _, name := range first {
		all = append(append(all, t.plan.callers(name)...), t.plan.callees(name)...)
		for _, up := range t.plan.callers(name) { // 上游坏了，它调的别的下游也跟着少请求
			all = append(all, t.plan.callees(up)...)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// until 到什么时候（没修好就到最后）
func (e *liveEvent) until(t *randomTruth) time.Time {
	if e.to.IsZero() {
		return cmp.Or(t.ended, t.broke.Add(t.plan.lasts))
	}
	return e.to
}

// touching [from, to] 里与 name 有关的几件事（故障与断数据；正常的变化不算）
func (j *randomJudge) touching(name string, from, to time.Time) (found []*liveEvent) {
	for _, e := range j.t.events {
		if (e.fault() || e.gap()) && !e.from.After(to) && !e.until(j.t).Before(from) && (e.gap() || slices.Contains(e.reach(j.t), name)) {
			found = append(found, e)
		}
	}
	return found
}

// causes [from, to] 里可能带出这一起的几件事。工作负载自己的毛病（没就绪、反复崩溃、发布卡住）只能来自它自己或它所在的节点，
// 上游下游坏了带不出来
func (j *randomJudge) causes(inc *pastIncident, from, to time.Time) []*liveEvent {
	return slices.DeleteFunc(j.touching(inc.name, from, to), func(e *liveEvent) bool { return !j.canCause(e, inc) })
}

func (j *randomJudge) canCause(e *liveEvent, inc *pastIncident) bool {
	if e.gap() || !strings.Contains(inc.subject, "/deployment/") && !strings.Contains(inc.subject, "/statefulset/") {
		return true
	}
	return slices.Contains(e.own(j.t), inc.name) || e.onNode()
}

func faultsIn(events []*liveEvent) []*liveEvent {
	return slices.DeleteFunc(slices.Clone(events), func(e *liveEvent) bool { return !e.fault() })
}

// around 这前后排了什么（写在说明里，查原因用）
func (j *randomJudge) around(at time.Time) string {
	var list []string
	for _, e := range j.t.events {
		if e.from.Before(at.Add(time.Minute)) && e.until(j.t).After(at.Add(-time.Hour)) {
			list = append(list, e.String())
		}
	}
	if len(list) == 0 {
		return "前后没有排任何事"
	}
	return "前后有：" + strings.Join(list, "；")
}

// judgeOpened 没有故障却开了
func (j *randomJudge) judgeOpened(inc *pastIncident) {
	at := inc.faultAt()
	if at.IsZero() || at.Before(j.t.broke) && inc.severityAt(j.t.ended) == "low" {
		return
	}
	near := j.causes(inc, at.Add(-calmAfter), at)
	if len(faultsIn(near)) > 0 {
		return
	}
	severity := inc.severityAt(j.t.ended)
	if severityRank[severity] < severityRank["medium"] {
		j.v.unclear[unclearLow]++
		return
	}
	names := []string{inc.name}
	if a := j.t.plan.app(inc.name); a != nil {
		names = append(names, j.t.plan.callees(inc.name)...)
	} else { // 节点、整个集群的日志：谁坏过都可能带到
		for _, a := range j.t.plan.apps {
			names = append(names, a.name)
		}
	}
	if slices.ContainsFunc(names, func(name string) bool { return j.t.slight(name, at.Add(-calmAfter), at) }) {
		j.v.unclear[unclearTrouble]++
		return
	}
	j.wrong(wrongFalse, inc.subject, at, "%s，%s；%s", severityWords[severity], problemOf(inc), j.around(at))
}

func problemOf(inc *pastIncident) string {
	first := inc.steps[0]
	switch {
	case first.Detector != nil:
		return first.Detector.Key
	case first.Problem != nil:
		return first.Problem.Signal + " " + first.Problem.Reason
	}
	return "没写是什么问题"
}

// judgeCleared 没好就写成已恢复；修好四十分钟还没恢复
func (j *randomJudge) judgeCleared(inc *pastIncident) {
	from := inc.faultAt()
	if from.IsZero() {
		return
	}
	for _, e := range faultsIn(j.causes(inc, inc.opened.Add(-calmAfter), inc.opened)) {
		if !slices.Contains(e.own(j.t), inc.name) {
			continue
		}
		for i, step := range inc.steps {
			at := inc.when[i]
			if step.Kind != "recovery_started" || at.Before(e.from) || !at.Before(e.until(j.t)) {
				continue
			}
			if slices.ContainsFunc(j.h.incidents, func(o *pastIncident) bool { return o != inc && o.name == inc.name && o.goingAt(at) }) {
				continue // 它身上还有别的一起开着：没说它好了
			}
			if why := j.stillBad(e, at); why != "" {
				j.wrong(wrongFalseClear, inc.subject, at, "%s，真相：%s；%s", severityWords[inc.severityAt(at)], why, j.around(at))
			}
		}
	}
	if len(faultsIn(j.causes(inc, inc.opened.Add(-calmAfter), inc.opened))) == 0 { // 本来就不该开的，另外算过了
		return
	}
	// 修好之后：它有关的故障都好了的最后一刻
	healed := j.t.broke
	for _, e := range j.causes(inc, inc.opened.Add(-calmAfter), j.t.ended) {
		if e.to.IsZero() {
			return
		}
		if e.to.After(healed) {
			healed = e.to
		}
	}
	due := healed.Add(clearWithin)
	if healed.Equal(j.t.broke) || inc.opened.After(due) || due.After(j.t.ended) || !inc.goingAt(due) {
		return
	}
	if !j.t.slight(inc.name, healed.Add(5*time.Minute), due) {
		j.wrong(wrongNoClear, inc.subject, due, "%s，修好于 %s；%s", severityWords[inc.severityAt(due)], spanText(healed.Sub(j.t.broke)), j.around(due))
	}
}

// stillBad 到这一刻为止的一段时间里一直明显坏着：是哪一种；不是为空
func (j *randomJudge) stillBad(e *liveEvent, at time.Time) string {
	from := at.Add(-badBeforeClear)
	if from.Before(e.from) {
		return ""
	}
	if e.is(faultNode) {
		return "节点还失联着"
	}
	for _, trouble := range []obviousTrouble{troubleDown, troubleFailing, troubleSlow, troubleSilent} {
		if !slices.Contains(troublesOf[e.kind], trouble.name) {
			continue
		}
		list := j.t.between(e.target, from, at)
		var requests float64
		for i, s := range list {
			if i > 0 {
				requests += s.usual * s.at.Sub(list[i-1].at).Seconds()
			}
		}
		bad := obviousNow[trouble.name]
		if len(list) > 5 && requests >= trouble.requests/2 && !slices.ContainsFunc(list, func(s truthSample) bool { return !bad(s) }) {
			return e.target + " " + trouble.name
		}
	}
	return ""
}

// judgeStrayNotices 没有故障却发了通知
func (j *randomJudge) judgeStrayNotices() {
	spoken := map[string]bool{}
	for _, item := range j.h.told {
		if item.incident != "" && !spoken[item.incident] && onlyRaised(item.title) {
			j.v.unclear[asideRaised]++
		}
		spoken[item.incident] = true
	}
	for _, item := range j.besidesClock() {
		if item.at.Before(j.t.broke) {
			j.wrong(wrongFalseTold, "平时", item.at, "%s", item.title)
			continue
		}
		names := item.names
		if len(names) == 0 {
			names = item.all
		}
		if len(names) == 0 && j.t.roughAt(item.at.Add(-time.Hour), item.at) { // 断断续续时说监控数据断了的，另外数
			continue
		}
		if len(names) == 0 { // Agent 离线、遥测断了这类说整个集群的
			names = []string{""}
		}
		inc := j.h.incident(item.incident)
		if slices.ContainsFunc(names, func(name string) bool {
			near := j.touching(name, item.at.Add(-toldAfter), item.at)
			if inc != nil {
				near = slices.DeleteFunc(near, func(e *liveEvent) bool { return !j.canCause(e, inc) })
			}
			return len(faultsIn(near)) > 0 || name == "" && len(near) > 0
		}) {
			continue
		}
		if inc != nil { // 真的坏过的不算
			if slices.ContainsFunc(append(j.t.plan.callees(inc.name), inc.name), func(name string) bool {
				return j.t.slight(name, inc.opened.Add(-calmAfter), item.at)
			}) {
				j.v.unclear[unclearTrouble]++
				continue
			}
		}
		j.wrong(wrongFalseTold, strings.Join(names, "、"), item.at, "%s；%s", item.title, j.around(item.at))
	}
}

func parseNumber(text string) float64 {
	v, _ := strconv.ParseFloat(text, 64)
	return v
}
