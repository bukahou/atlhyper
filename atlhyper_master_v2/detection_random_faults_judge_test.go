package atlhyper_master_v2

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// 一件件故障看过去：开没开、告诉没告诉人、归没归到一起、源头对不对、通知里写的对不对

// troublesOf 各种故障明显起来是哪种样子；没写的不判「明显」
var troublesOf = map[string][]string{
	faultUnready: {troubleDown.name}, faultCrash: {troubleDown.name}, faultRelease: {troubleDown.name}, faultBlink: {troubleDown.name},
	faultFails: {troubleFailing.name}, faultTogether: {troubleDown.name, troubleFailing.name}, faultSlow: {troubleSlow.name}, faultDrop: {troubleSilent.name},
	faultOpSlow: {troubleSlow.name}, faultOpFails: {troubleFailing.name}, faultQuota: {troubleDown.name}, faultRollback: {troubleDown.name},
	faultSpread: {troubleDown.name}, faultDepSlow: {troubleSlow.name}, faultDepFails: {troubleFailing.name}, faultOwnQuery: {troubleSlow.name}, faultMoreCalls: {troubleSlow.name}, faultPool: {troubleSlow.name},
	faultNewWorse: {troubleSlow.name, troubleFailing.name}, faultNewSilent: {troubleSilent.name},
}

// ownSpell 一段明显坏着的时间，与坏的是谁
type ownSpell struct {
	spell
	names []string
}

// obviousSpells 这件故障明显坏着的几段
func (j *randomJudge) obviousSpells(e *liveEvent) (found []ownSpell) {
	until := e.until(j.t)
	switch {
	case e.is(faultBlink) && e.rests > briefGood:
		if e.lives >= 30*time.Second && float64(e.lives) >= blinkingShare*float64(e.lives+e.rests) && until.Sub(e.from) >= troubleBlinking.lasts {
			found = append(found, ownSpell{spell{troubleBlinking, e.from, until, false}, e.own(j.t)})
		}
		return found
	case e.is(faultNode, faultOutside):
		trouble := troubleNode
		if e.is(faultOutside) {
			trouble = troubleDown
		}
		if until.Sub(e.from) >= trouble.lasts {
			found = append(found, ownSpell{spell{trouble, e.from, until, false}, e.own(j.t)})
		}
		return found
	}
	for _, name := range append([]string{e.target}, e.also...) {
		for _, sp := range j.t.spells(name, e.from, until) {
			if a := j.t.plan.app(name); a != nil && (a.recreate || a.stateful && a.want == 1) && e.is(faultRelease) {
				if sp.obviousTrouble = troubleRelease; sp.to.Sub(sp.from) < sp.lasts {
					continue
				}
			}
			if slices.Contains(troublesOf[e.kind], sp.name) {
				found = append(found, ownSpell{sp, []string{name}})
			}
		}
	}
	return found
}

func overlap(a, b []string) bool {
	return slices.ContainsFunc(a, func(name string) bool { return slices.Contains(b, name) })
}

func (j *randomJudge) judgeNoticed(e *liveEvent) {
	spells := j.obviousSpells(e)
	if len(spells) == 0 {
		if !slices.ContainsFunc(j.h.incidents, func(inc *pastIncident) bool {
			return slices.Contains(e.own(j.t), inc.name) && !inc.opened.Before(e.from) && inc.opened.Before(e.until(j.t).Add(calmAfter))
		}) {
			j.v.unclear[unclearFault]++
		}
		return
	}
	for _, sp := range spells {
		openBy, tellBy, excused := j.allow(sp, sp.from.Add(sp.openWithin), sp.from.Add(sp.toldWithin))
		switch {
		case excused:
			j.v.unclear[unclearWindow]++
			continue
		case sp.few:
			j.v.unclear[unclearFew]++
			continue
		case sp.to.Sub(sp.from) < sp.lasts+2*time.Minute:
			j.v.unclear[unclearBriefly]++
			continue
		case slices.ContainsFunc(j.t.events, func(o *liveEvent) bool {
			return o.gap() && o.from.Before(tellBy) && o.until(j.t).After(sp.from.Add(-calmAfter))
		}):
			j.v.unclear[unclearGap]++
			continue
		case sp.name == troubleSilent.name && slices.ContainsFunc(j.t.plan.callers(sp.names[0]), func(up string) bool {
			return j.t.slight(up, sp.from.Add(-calmAfter), openBy) || j.t.starved(up, sp.from.Add(-calmAfter), openBy)
		}) || sp.name == troubleSilent.name && slices.ContainsFunc(j.t.events, func(o *liveEvent) bool { // 同时还从外面打不开
			return o.is(faultOutside) && o.from.Before(openBy) && o.until(j.t).After(sp.from)
		}):
			j.v.unclear[unclearUpstream]++
			continue
		}
		j.v.obvious++
		about := strings.Join(sp.names, "、")
		truth := fmt.Sprintf("%s %s 从 %s 到 %s；%s", about, sp.name, spanText(sp.from.Sub(j.t.broke)), spanText(sp.to.Sub(j.t.broke)), j.around(sp.from))
		first := time.Time{} // 最早什么时候有一起开着的
		for _, inc := range j.h.incidents {
			if !slices.Contains(sp.names, inc.name) {
				continue
			}
			if at := inc.goingSince(e.from, sp.to); !at.IsZero() && (first.IsZero() || at.Before(first)) {
				first = maxTime(at, sp.from)
			}
		}
		switch {
		case first.IsZero():
			j.wrong(wrongMissed, about, sp.from, "%s", truth)
		case first.After(openBy):
			j.wrong(wrongLate, about, sp.from, "%s 才开；%s", spanText(first.Sub(sp.from)), truth)
		}
		told := time.Time{}
		for _, item := range j.h.told {
			if item.recovered || !overlap(sp.names, item.all) || item.at.After(sp.to.Add(2*time.Minute)) {
				continue
			}
			inc := j.h.incident(item.incident)
			if item.at.Before(e.from) && (inc == nil || !inc.goingAt(sp.from)) {
				continue
			}
			told = maxTime(item.at, sp.from)
			break
		}
		switch {
		case told.IsZero():
			j.wrong(wrongSilent, about, sp.from, "%s", truth)
		case told.After(tellBy):
			j.wrong(wrongToldLate, about, sp.from, "%s 才说；%s", spanText(told.Sub(sp.from)), truth)
		}
	}
}

// apart 前后没有别的相干的故障、数据也没断：归组与条数才判得清。only 前后一件别的故障都没有
func (j *randomJudge) apart(e *liveEvent) (apart, only bool) {
	from, to := e.from.Add(-apartBefore), e.until(j.t).Add(apartAfter)
	mine := slices.DeleteFunc(e.reach(j.t), func(name string) bool { return name == "logs" })
	apart, only = true, true
	for _, o := range j.t.events {
		if o == e || o.chain > 0 && o.chain == e.chain || !o.fault() && !o.gap() || o.from.After(to) || o.until(j.t).Before(from) {
			continue
		}
		only = false
		if o.gap() || overlap(mine, o.reach(j.t)) {
			apart = false
		}
	}
	return apart, only
}

func (j *randomJudge) judgeGrouped(e *liveEvent) {
	apart, only := j.apart(e)
	if !apart || e.is(faultLeak, faultAccepted, faultLeakOn) || e.chain > 0 && !e.first {
		return
	}
	until, own, reach := e.until(j.t), e.own(j.t), e.reach(j.t)
	most, firstHealed := mostNotices, until
	if e.chain > 0 {
		until, firstHealed, own, reach = j.wholeChain(e)
		most = len(own) + chainNotices
	}
	if !only {
		reach = slices.DeleteFunc(reach, func(name string) bool { return name == "logs" })
	}
	messages, titles := map[int]bool{}, []string{}
	for _, item := range j.h.told {
		names := item.names
		if len(names) == 0 {
			names = item.all
		}
		if item.at.Before(e.from) || item.at.After(until.Add(toldAfter)) || !overlap(names, reach) {
			continue
		}
		messages[item.message] = true
		titles = append(titles, spanText(item.at.Sub(j.t.broke))+" "+item.title)
	}
	if len(messages) > most {
		if e.is(faultCron) {
			j.v.unclear["定时任务失败的定时提醒"]++
		} else {
			j.wrong(wrongNoisy, e.target, e.from, "%d 条：%s；%s", len(messages), strings.Join(titles, " | "), e)
		}
	}
	at := firstHealed
	party, roots := j.h.partyAt(at)
	things, list := map[string]bool{}, []string{}
	ownOpened, wrongRoots := false, []string{}
	for _, inc := range j.h.incidents {
		if inc.faultAt().IsZero() || inc.opened.Before(e.from) || inc.opened.After(at) || !slices.Contains(reach, inc.name) || !j.canCause(e, inc) {
			continue
		}
		mine := slices.Contains(own, inc.name)
		ownOpened = ownOpened || mine
		if severityRank[inc.severityAt(at)] < severityRank["medium"] {
			continue
		}
		things[party[inc.id]] = true
		text := fmt.Sprintf("%s %s（%s 开）", inc.subject, severityWords[inc.severityAt(at)], spanText(inc.opened.Sub(j.t.broke)))
		if root := j.h.incident(roots[inc.id]); root != nil && root != inc {
			text += "←" + root.subject
		}
		list = append(list, text)
		if root := j.h.incident(roots[inc.id]); root != nil && !slices.Contains(own, root.name) {
			wrongRoots = append(wrongRoots, inc.subject+"←"+root.subject)
		} else if root != nil && e.chain > 0 && root.name != e.target && root != inc && inc.name != e.target {
			j.v.unclear[asideMiddleRoot]++
		}
	}
	switch {
	case len(things) > 1:
		j.wrong(wrongSplit, e.target, e.from, "%d 团：%s；%s", len(things), strings.Join(list, "，"), e)
	case len(things) == 1 && (len(wrongRoots) > 0 || !ownOpened):
		j.wrong(wrongRoot, e.target, e.from, "%s；%s", strings.Join(list, "，"), e)
	}
}

// judgeTexts 通知里写的开始时刻、持续时间、几个数
func (j *randomJudge) judgeTexts(e *liveEvent) {
	spells := j.obviousSpells(e)
	if apart, _ := j.apart(e); !apart || len(spells) == 0 || e.is(faultBlink) || e.chain > 0 { // 一层层拖垮的，别的几层也让它坏着
		return
	}
	sp := spells[0]
	for _, item := range j.h.told {
		inc := j.h.incident(item.incident)
		if inc == nil || !slices.Contains(sp.names, inc.name) || inc.opened.Before(e.from) || item.at.After(e.until(j.t).Add(toldAfter)) {
			continue
		}
		if !item.started.IsZero() && (item.started.Before(e.from.Add(-startOff)) || item.started.After(sp.from.Add(startOff))) {
			j.wrong(wrongStart, inc.subject, item.at, "写的 %s，真的 %s：%s；%s", spanText(item.started.Sub(j.t.broke)), spanText(sp.from.Sub(j.t.broke)), item.title, e)
		}
		if item.recovered && item.lasted > 0 && !e.to.IsZero() && (item.lasted < sp.to.Sub(sp.from)-lastsOff || item.lasted > e.to.Sub(e.from)+lastsOff) {
			j.wrong(wrongLasts, inc.subject, item.at, "写的 %s，真的 %s：%s；%s", spanText(item.lasted), spanText(e.to.Sub(e.from)), item.title, e)
		}
		if item.recovered || !strings.Contains(inc.subject, "/service/") {
			continue
		}
		failing, p95 := j.t.worst(inc.name, e.from, item.at)
		settled := item.at.Sub(sp.from) >= 8*time.Minute && e.ramp == 0
		check := func(what string, wrote, truth float64) {
			if wrote > truth*ratioOff || settled && wrote < truth/ratioOff {
				j.wrong(wrongNumber, inc.subject, item.at, "%s 写的 %.3g，真的 %.3g：%s；%s", what, wrote, truth, item.title, e)
			}
		}
		if m := failingText.FindStringSubmatch(item.title); m != nil && e.is(faultFails, faultTogether) {
			check("错误率", parseNumber(m[1])/100, failing)
		}
		if m := latencyText.FindStringSubmatch(item.title); m != nil && e.is(faultSlow) {
			wrote := parseNumber(m[1])
			if m[2] == "秒" || m[2] == "s" {
				wrote *= 1000
			}
			check("P95", wrote, p95)
		}
	}
}

// judgeMerged 互不调用、不在同一台坏节点上的两件故障归成了一起
func (j *randomJudge) judgeMerged() {
	for i, a := range j.t.events {
		for _, b := range j.t.events[i+1:] {
			if !a.fault() || !b.fault() || a.onNode() || b.onNode() || a.is(faultOutside) || b.is(faultOutside) {
				continue
			}
			from, to := b.from, a.until(j.t)
			if u := b.until(j.t); u.Before(to) {
				to = u
			}
			if to.Sub(from) < 5*time.Minute || j.related(a, b) {
				continue
			}
			_, roots := j.h.partyAt(to)
			for _, x := range j.h.incidents {
				for _, y := range j.h.incidents {
					if x != y && x.name != "logs" && y.name != "logs" && slices.Contains(a.own(j.t), x.name) && slices.Contains(b.own(j.t), y.name) && (roots[x.id] == roots[y.id] || j.h.sameGroup(x.id, y.id)) && x.goingAt(to.Add(-time.Second)) && y.goingAt(to.Add(-time.Second)) {
						j.wrong(wrongMerged, x.subject, to, "与 %s 归在一起；%s ／ %s", y.subject, a, b)
						return
					}
				}
			}
		}
	}
}

func (j *randomJudge) related(a, b *liveEvent) bool {
	for _, x := range a.own(j.t) {
		line := append(append(j.t.plan.callers(x), j.t.plan.callees(x)...), x)
		if overlap(line, b.own(j.t)) {
			return true
		}
	}
	return false
}
