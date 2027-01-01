package atlhyper_master_v2

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 20001 号起另外判的：几处合成一件合得对不对、源头说得对不对、看不见的时候说没说。真相是剧本里排的：哪几处是同一件事弄坏的

const (
	wrongJoined    = "合错：不相干的合成了一件"
	wrongApart     = "漏合：同一个原因的列成几件"
	wrongBlamed    = "源头说错"
	wrongLeft      = "别的都好了，剩下没好的没说"
	wrongBlind     = "看不见了二十分钟还没说"
	wrongAccused   = "发布判断冤枉"
	wrongExcused   = "发布判断漏了"
	wrongFigures   = "发布判断写的数不对"
	wrongShipQuiet = "发布后一个请求都没有，只说看不出"
	wrongUnnamed   = "合成一件里坏了的那个，一条都没点到名"
	textBothWays   = "通知：说全都好了，又说还没好的"
	textUsual      = "通知：写的平时与真的平时差几倍"

	// blindTold 整个集群的监控数据断了，最晚多久该告诉人
	blindTold = 20 * time.Minute
	// leftTold 一件里别的都好了，还剩一个没好，最晚多久该有一条提到它
	leftTold = 30 * time.Minute
)

var claimWrongs = []string{wrongJoined, wrongApart, wrongBlamed, wrongLeft, wrongBlind, wrongAccused, wrongExcused, wrongFigures, wrongShipQuiet, wrongUnnamed, textBothWays, textUsual}

// tally 数一数：不算错的、分几成的
func (v *randomVerdict) tally(what string) {
	if v.claims == nil {
		v.claims = map[string]int{}
	}
	v.claims[what]++
}

func (j *randomJudge) judgeClaims() {
	if j.t.plan.seed <= lastMoreSeed {
		return
	}
	j.judgeJoined()
	j.judgeLeft()
	j.judgeBlind()
	j.judgeReleases()
	j.judgeClaimTexts()
}

// madeBy 到这一刻为止能弄出这一起的几件事（按在剧本里的次序）
func (j *randomJudge) madeBy(inc *pastIncident, at time.Time) (found []int) {
	for i, e := range j.t.events {
		if e.fault() && !e.from.After(at) && !e.until(j.t).Before(at.Add(-calmAfter)) && slices.Contains(e.reach(j.t), inc.name) && j.canCause(e, inc) {
			found = append(found, i)
		}
	}
	return found
}

// oneRow 事件列表里的一行：里面的各起
func oneRow(row *aiops.Incident) (ids []string) {
	ids = []string{row.ID}
	if row.CoGroup != nil {
		for _, m := range row.CoGroup.Members {
			ids = append(ids, m.IncidentID)
		}
	}
	for _, m := range row.Impacted {
		ids = append(ids, m.IncidentID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// how 这两起是怎么到一行里的
func how(row *aiops.Incident, a, b string) string {
	in := func(id string) bool {
		return row.CoGroup != nil && slices.ContainsFunc(row.CoGroup.Members, func(m aiops.IncidentLinkRef) bool { return m.IncidentID == id })
	}
	if in(a) && in(b) {
		return "同组 " + row.CoGroup.Kind
	}
	return "归到下面"
}

func (j *randomJudge) judgeJoined() {
	joined, apart, blamed, unnamed, groups := map[[2]int]bool{}, map[int]bool{}, map[int]string{}, map[string]bool{}, map[string]string{}
	for _, look := range j.t.looks {
		rowOf := map[int][]string{} // 哪件事 → 单独由它弄出来的几起在哪几行（行的主体）
		for _, row := range look.rows {
			j.countMixed(row, look.at, groups)
			var going []*pastIncident
			for _, id := range oneRow(row) {
				if inc := j.h.incident(id); inc != nil && inc.goingAt(look.at) && inc.name != "logs" {
					going = append(going, inc)
				}
			}
			for x, a := range going {
				mine := j.madeBy(a, look.at)
				if len(mine) == 1 && severityRank[a.severityAt(look.at)] >= severityRank["medium"] {
					if !slices.Contains(rowOf[mine[0]], row.Subject) {
						rowOf[mine[0]] = append(rowOf[mine[0]], row.Subject)
					}
					if said := j.sourceSaid(row, a, j.t.events[mine[0]]); said != "" {
						blamed[mine[0]] = said
					}
				}
				j.judgeNamed(row, a, look.at, unnamed)
				for _, b := range going[x+1:] {
					theirs := j.madeBy(b, look.at)
					if len(mine) == 0 || len(theirs) == 0 || slices.ContainsFunc(mine, func(i int) bool { return slices.Contains(theirs, i) }) {
						continue
					}
					pair := [2]int{min(mine[0], theirs[0]), max(mine[0], theirs[0])}
					if joined[pair] {
						continue
					}
					joined[pair] = true
					e, o := j.t.events[pair[0]], j.t.events[pair[1]]
					tag := "互不调用"
					if j.related(e, o) {
						tag = "上下游"
					}
					j.wrong(wrongJoined, a.subject, look.at, "与 %s 在 %s 那一行（%s，%s）；%s ／ %s", b.subject, row.Subject, how(row, a.id, b.id), tag, e, o)
				}
			}
		}
		for i, rows := range rowOf {
			if e := j.t.events[i]; len(rows) > 1 && !apart[i] {
				apart[i] = true
				j.wrong(wrongApart, e.target, look.at, "%d 行：%s；%s", len(rows), strings.Join(rows, "、"), e)
			}
		}
	}
	for _, what := range groups {
		j.v.tally(what)
	}
	for i, said := range blamed {
		e := j.t.events[i]
		if j.v.tally("源头（" + e.kind + "）" + said); strings.HasPrefix(said, "说成了") {
			j.wrong(wrongBlamed, e.target, e.from, "%s；%s", said, e)
		}
	}
	slices.SortStableFunc(j.v.findings, func(a, b finding) int { return int((a.at - b.at) / time.Second) })
}

// countMixed 合成的各组里面，是一个原因的、混进了不相干的各有几组（同一组看几次，算最后一次）
func (j *randomJudge) countMixed(row *aiops.Incident, at time.Time, groups map[string]string) {
	if row.CoGroup == nil || row.CoGroup.Size < 2 {
		return
	}
	var each [][]int
	for _, m := range row.CoGroup.Members {
		if inc := j.h.incident(m.IncidentID); inc != nil && inc.goingAt(at) && inc.name != "logs" {
			if by := j.madeBy(inc, at); len(by) > 0 {
				each = append(each, by)
			}
		}
	}
	if len(each) < 2 {
		return
	}
	what := "里面是一个原因"
	for i, a := range each {
		for _, b := range each[i+1:] {
			if !slices.ContainsFunc(a, func(e int) bool { return slices.Contains(b, e) }) {
				what = "混进了不相干的"
			}
		}
	}
	groups[row.CoGroup.ID] = "合成一件（" + row.CoGroup.Kind + "）" + what
}

// sourceSaid 这一行把这一起说成谁带的，与真相比：说对了 / 没说 / 说成了……；不看的为空
func (j *randomJudge) sourceSaid(row *aiops.Incident, inc *pastIncident, e *liveEvent) string {
	place, address := "", ""
	if row.Blamed != nil {
		place, address = row.Blamed.Name, row.Blamed.Address
	} else if c := row.CoGroup; c != nil && c.Shared != nil && c.Shared.Source {
		place, address = c.Shared.Name, c.Shared.Address
	}
	if e.is(faultDepSlow, faultDepFails) {
		dep := j.t.plan.deps[slices.IndexFunc(j.t.plan.deps, func(d randomDep) bool { return d.key == e.dep })]
		switch {
		case place == "":
			return "没说是外面那一处"
		case place != dep.title(), address != "" && dep.address != "" && !strings.HasPrefix(dep.address, address):
			return "说成了 " + place + "@" + address
		}
		return "说对了"
	}
	if place != "" {
		return "说成了 " + place + "@" + address
	}
	if e.is(faultSpread) {
		return "" // 源头本来就看不到，不该说
	}
	if name := nameOf(row.Subject); !slices.Contains(e.own(j.t), name) && slices.Contains(e.own(j.t), inc.name) {
		return "说成了 " + name
	}
	return "说对了"
}

// judgeLeft 一个原因弄坏的几处都好了，里面另有原因的那一个还坏着：之后要有一条提到它
func (j *randomJudge) judgeLeft() {
	for _, e := range j.t.events {
		if !e.is(faultSpread) {
			continue
		}
		for _, own := range j.t.events {
			if own == e || !own.fault() || !slices.Contains(e.own(j.t), own.target) || own.from.After(e.until(j.t)) || own.until(j.t).Sub(e.until(j.t)) < 15*time.Minute || own.pods > 0 && own.pods < j.t.plan.app(own.target).want {
				continue
			}
			from := e.until(j.t)
			if !slices.ContainsFunc(j.h.told, func(item told) bool {
				return !item.recovered && slices.Contains(item.all, own.target) && item.at.After(from) && item.at.Before(minTime(from.Add(leftTold), own.until(j.t)))
			}) && !slices.ContainsFunc(j.h.told, func(item told) bool { // 它自己单独说过、还没说好，也算说清了
				return !item.recovered && item.at.After(own.from) && item.at.Before(from) && len(item.all) == 1 && item.all[0] == own.target
			}) {
				j.wrong(wrongLeft, own.target, from, "%s ／ %s", own, e)
			}
		}
	}
}

// judgeBlind 整个集群的数断了二十分钟以上：有没有一条说看不见了；一台节点的读数断了半小时以上的只数一数
func (j *randomJudge) judgeBlind() {
	says := func(from, to time.Time, is func(item told) bool) bool {
		return slices.ContainsFunc(j.h.told, func(item told) bool { return item.at.After(from) && item.at.Before(to) && is(item) })
	}
	for _, e := range j.t.events {
		until := e.until(j.t)
		switch {
		case e.is(gapWrites, gapAgent, gapStation) && until.Sub(e.from) > blindTold+2*time.Minute:
			if !says(e.from, e.from.Add(blindTold), func(item told) bool { return item.incident == "" && len(item.all) == 0 }) {
				j.wrong(wrongBlind, "", e.from, "%s", e)
			}
		case e.is(gapNode) && until.Sub(e.from) > 30*time.Minute:
			if says(e.from, until, func(item told) bool { return slices.Contains(item.all, e.target) }) {
				j.v.tally("一台节点的读数断了半小时以上，说了")
			} else {
				j.v.tally("一台节点的读数断了半小时以上，没说")
			}
		}
	}
}

// claimBoard 各类数一数
func claimBoard(results []*randomResult) string {
	sum := map[string]int{}
	for _, r := range results {
		if r != nil {
			for what, n := range r.verdict.claims {
				sum[what] += n
			}
		}
	}
	var lines []string
	for what, n := range sum {
		lines = append(lines, fmt.Sprintf("  %s：%d\n", what, n))
	}
	slices.Sort(lines)
	return "数一数：\n" + strings.Join(lines, "")
}
