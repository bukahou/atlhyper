package atlhyper_master_v2

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 10001 号起的情形另外判的：维护时段、内存漏、认作新的平时、数据断断续续、两个集群。通知的字在 detection_more_texts_test.go

const (
	unclearWindow   = "在维护时段里就好了，不用告诉"
	asideMiddleRoot = "一层层拖垮的，源头指到了中间一层"
	asideRecurred   = "说又复发了，真相里前一刻钟都好好的"
)

var moreWrongs = []string{wrongWindowTold, wrongLeakLate, wrongAcceptedNoise, wrongAcceptedMiss, wrongGapNoisy, wrongCrossCluster, textNothing, textNumber, textObject, textNoRecover, textTwoTales, textLanguage}

// moreTruth 10001 号起才记的真相
type moreTruth struct {
	killed     map[string][]time.Time // 各服务的容器因内存到上限被终止的时刻
	acceptedAt time.Time              // 人认作新的平时的时刻；零 = 没认成
	accepting  []string               // 没认成的话，为什么
}

// allow 维护时段里、数据断断续续时，最晚多久该开、该告诉；在时段里就好了的不要求
func (j *randomJudge) allow(sp ownSpell, openBy, tellBy time.Time) (time.Time, time.Time, bool) {
	if j.t.roughAt(sp.from.Add(-calmAfter), tellBy) {
		openBy, tellBy = openBy.Add(roughSlack), tellBy.Add(roughSlack)
	}
	for _, e := range j.t.events {
		if !e.covers(j.t, sp.names[0], sp.from) {
			continue
		}
		ends := e.until(j.t)
		if sp.to.Before(ends.Add(windowTold + 2*time.Minute)) {
			return openBy, tellBy, true
		}
		openBy, tellBy = maxTime(openBy, ends.Add(windowTold)), maxTime(tellBy, ends.Add(windowTold)) // 时段里开的算计划内，到点才转成故障
	}
	return openBy, tellBy, false
}

// wholeChain 一条链合起来：最后一层什么时候好、最早哪一层先好（这一刻全都坏着）、都有谁、牵连到谁
func (j *randomJudge) wholeChain(e *liveEvent) (until, firstHealed time.Time, own, reach []string) {
	firstHealed = j.t.ended
	for _, part := range e.chainParts(j.t) {
		healed := part.until(j.t)
		if until = maxTime(until, healed); healed.Before(firstHealed) {
			firstHealed = healed
		}
		own = append(own, part.own(j.t)...)
		reach = append(reach, part.reach(j.t)...)
	}
	return until, firstHealed, own, reach
}

func (j *randomJudge) judgeMore() {
	if j.t.plan.theme == "" && !*randomTexts {
		return
	}
	j.judgeTold()
	if j.t.plan.theme == "" {
		return
	}
	j.judgeWindow()
	j.countIdleRecurrences()
	j.judgeRough()
	j.judgeClusters()
	for _, e := range j.t.events {
		switch e.kind {
		case faultLeakOn:
			j.judgeLeak(e)
		case faultAccepted:
			j.judgeAccepted(e)
		}
	}
}

// judgeWindow 维护时段里才出的不通知
func (j *randomJudge) judgeWindow() {
	for _, item := range j.h.told {
		inc := j.h.incident(item.incident)
		if inc == nil || item.recovered {
			continue
		}
		for _, e := range j.t.events {
			if e.covers(j.t, inc.name, inc.opened) && item.at.Before(e.until(j.t)) {
				j.wrong(wrongWindowTold, inc.subject, item.at, "%s；%s", item.title, e)
			}
		}
	}
}

// judgeLeak 内存漏到上限之前告诉人；漏得太快的不判
func (j *randomJudge) judgeLeak(e *liveEvent) {
	full := e.until(j.t).Add(time.Hour)
	if killed := j.t.killed[e.target]; len(killed) > 0 {
		full = killed[0]
	}
	if e.fills < leakSlowEnough {
		j.v.unclear["几个小时就漏满，来不及说"]++
		return
	}
	if full.After(e.until(j.t)) && float64(e.lasts) < 0.93*float64(e.fills) {
		j.v.unclear["还没到上限就换掉了"]++
		return
	}
	j.v.obvious++
	by := minTime(full.Add(-leakTold), e.until(j.t))
	for _, item := range j.h.told {
		if !item.recovered && slices.Contains(item.all, e.target) && !item.at.Before(e.from) && !item.at.After(by) {
			return
		}
	}
	first := "一直没说"
	for _, item := range j.h.told {
		if !item.recovered && slices.Contains(item.all, e.target) && item.at.After(e.from) {
			first = spanText(item.at.Sub(j.t.broke)) + " 才说：" + item.title
			break
		}
	}
	j.wrong(wrongLeakLate, e.target, e.from, "%s 到上限，%s；%s", spanText(full.Sub(j.t.broke)), first, e)
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// judgeAccepted 认作新的平时之后：停在那里的不再报，又变差的照报
func (j *randomJudge) judgeAccepted(e *liveEvent) {
	if j.t.acceptedAt.IsZero() {
		j.v.unclear["满了一天也没能认作新的平时"]++
		return
	}
	turns := e.from.Add(e.turns - e.at)
	again := turns
	if e.then == thenBetter {
		again = turns.Add(betterFor)
	}
	quiet := again
	if e.then == thenStays {
		quiet = j.t.ended
	}
	var opened, told time.Time
	for _, inc := range j.h.incidents {
		if inc.name != e.target || !inc.opened.After(j.t.acceptedAt) || severityRank[inc.severityAt(j.t.ended)] < severityRank["medium"] {
			continue
		}
		if inc.opened.Before(quiet) {
			j.wrong(wrongAcceptedNoise, inc.subject, inc.opened, "%s 认下，之后没变；%s", spanText(j.t.acceptedAt.Sub(j.t.broke)), e)
			continue
		}
		if opened.IsZero() {
			opened = inc.opened
		}
	}
	if e.then == thenStays {
		return
	}
	for _, item := range j.h.told {
		if !item.recovered && item.at.After(again) && slices.Contains(item.all, e.target) {
			told = item.at
			break
		}
	}
	j.v.obvious++
	switch {
	case opened.IsZero() || opened.After(again.Add(acceptedOpen)):
		j.wrong(wrongAcceptedMiss, e.target, again, "%s；%s", map[bool]string{true: "一直没开", false: spanText(opened.Sub(again)) + " 才开"}[opened.IsZero()], e)
	case told.IsZero() || told.After(again.Add(acceptedTold)):
		j.wrong(wrongAcceptedMiss, e.target, again, "%s；%s", map[bool]string{true: "开了但没告诉人", false: spanText(told.Sub(again)) + " 才说"}[told.IsZero()], e)
	}
}

// judgeRough 数据断断续续的一段里，说监控数据断了的不超过几条
func (j *randomJudge) judgeRough() {
	for _, e := range j.t.events {
		if !e.rough() {
			continue
		}
		titles := []string{}
		for _, item := range j.h.told {
			if len(item.names) == 0 && len(item.all) == 0 && item.at.After(e.from) && item.at.Before(e.until(j.t).Add(time.Hour)) {
				titles = append(titles, spanText(item.at.Sub(j.t.broke))+" "+item.title)
			}
		}
		if len(titles) > roughNotices {
			j.wrong(wrongGapNoisy, "", e.from, "%d 条：%s；%s", len(titles), strings.Join(titles[:roughNotices+1], " | "), e)
		}
	}
}

// judgeClusters 两个集群的事不写在一条里，也不归成一起
func (j *randomJudge) judgeClusters() {
	if j.t.plan.west == 0 {
		return
	}
	west := func(name string) bool {
		if a := j.t.plan.app(name); a != nil {
			return a.west
		}
		return name >= randomNode(j.t.plan.nodes) && strings.HasPrefix(name, "node-")
	}
	seen := map[int]map[bool]bool{}
	for _, item := range j.h.told {
		for _, name := range item.all {
			if name == "logs" {
				continue
			}
			if seen[item.message] == nil {
				seen[item.message] = map[bool]bool{}
			}
			if seen[item.message][west(name)] = true; len(seen[item.message]) == 2 {
				j.wrong(wrongCrossCluster, name, item.at, "%s", item.title)
				seen[item.message] = map[bool]bool{west(name): true}
			}
		}
	}
}

// moreBoard 按哪一类事分的小计；没有故障的种子里开了、说了什么
func moreBoard(results []*randomResult) string {
	var b strings.Builder
	type sum struct{ seeds, clean, faults, incidents, messages, calm, calmClean, calmOpened, calmTold int }
	by, order := map[string]*sum{}, []string{}
	var stray []string
	for _, r := range results {
		if r == nil || r.plan.theme == "" {
			continue
		}
		s := by[r.plan.theme]
		if s == nil {
			s = &sum{}
			by[r.plan.theme] = s
			order = append(order, r.plan.theme)
		}
		v := r.verdict
		s.seeds, s.faults, s.incidents, s.messages = s.seeds+1, s.faults+v.faults, s.incidents+v.incidents, s.messages+v.messages
		if len(v.findings) == 0 {
			s.clean++
		}
		if slices.ContainsFunc(r.plan.events, func(e randomEvent) bool { return e.fault() }) {
			continue
		}
		s.calm++
		opened := 0
		for _, inc := range r.history.incidents {
			if !inc.faultAt().IsZero() && severityRank[inc.severityAt(r.truth.ended)] >= severityRank["medium"] {
				opened++
				stray = append(stray, fmt.Sprintf("%d\t%s\t%s\t%s", r.plan.seed, spanText(inc.opened.Sub(r.truth.broke)), inc.subject, problemOf(inc)))
			}
		}
		if s.calmOpened, s.calmTold = s.calmOpened+opened, s.calmTold+v.messages; opened == 0 && v.messages == 0 {
			s.calmClean++
		}
		for _, item := range r.history.told {
			stray = append(stray, fmt.Sprintf("%d\t%s\t通知\t%s", r.plan.seed, spanText(item.at.Sub(r.truth.broke)), item.title))
		}
	}
	for _, theme := range order {
		s := by[theme]
		fmt.Fprintf(&b, "%s：%d 个种子，%d 个没有不该有的表现；%d 件故障，开了 %d 起，%d 条通知。没有故障的 %d 个，其中 %d 个安安静静，另外的开了 %d 起中以上、发了 %d 条\n", theme, s.seeds, s.clean, s.faults, s.incidents, s.messages, s.calm, s.calmClean, s.calmOpened, s.calmTold)
	}
	b.WriteString("没有故障的种子里开的、说的：\n")
	for _, line := range stray {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	for _, r := range results {
		if r != nil {
			for _, why := range r.truth.accepting {
				fmt.Fprintf(&b, "  %d 没认成：%s\n", r.plan.seed, why)
			}
			for _, one := range r.verdict.idle {
				fmt.Fprintf(&b, "  %d 没再坏却说复发：%s\n", r.plan.seed, one)
			}
		}
	}
	return b.String()
}

// countIdleRecurrences 服务恢复之后又说复发，而真相里它与它调用的前一刻钟都没有失败、没有慢、请求没有少：数一数，写出是哪一种信号
func (j *randomJudge) countIdleRecurrences() {
	for _, inc := range j.h.incidents {
		if !strings.Contains(inc.subject, "/service/") || severityRank[inc.severityAt(j.t.ended)] < severityRank["medium"] {
			continue
		}
		for i, step := range inc.steps {
			at := inc.when[i]
			if step.Kind != aiops.TransitionRecurred || slices.ContainsFunc(append(j.t.plan.callees(inc.name), inc.name), func(name string) bool {
				return j.t.slight(name, at.Add(-15*time.Minute), at) || j.t.starved(name, at.Add(-15*time.Minute), at) ||
					slices.ContainsFunc(j.t.between(name, at.Add(-15*time.Minute), at), func(s truthSample) bool { return s.slower >= 1.3 })
			}) {
				continue
			}
			j.v.unclear[asideRecurred]++
			if *showRandom {
				j.v.idle = append(j.v.idle, fmt.Sprintf("%s %s %s", spanText(at.Sub(j.t.broke)), inc.subject, problemOf(&pastIncident{steps: inc.steps[i : i+1]})))
			}
		}
	}
}
