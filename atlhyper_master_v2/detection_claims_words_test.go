package atlhyper_master_v2

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 20001 号起另外看的字：合成一件的点没点到名、前后两半打不打架、写的「平时」是不是真的平时

var (
	usualFailing = regexp.MustCompile(`平时(?:最多)? ?(\d+(?:\.\d+)?)%`)
	usualLatency = regexp.MustCompile(`平时最多 (\d+(?:\.\d+)?) ?(毫秒|秒)`)
)

// judgeNamed 编在一组里、自己也坏着（中以上）的，到它好为止至少有一条写到它的名字。被带着坏的不要求
func (j *randomJudge) judgeNamed(row *aiops.Incident, inc *pastIncident, at time.Time, done map[string]bool) {
	if done[inc.id] || row.CoGroup == nil || row.CoGroup.Size < 2 || severityRank[inc.severityAt(at)] < severityRank["medium"] ||
		!slices.ContainsFunc(row.CoGroup.Members, func(m aiops.IncidentLinkRef) bool { return m.IncidentID == inc.id }) ||
		!slices.ContainsFunc(j.madeBy(inc, at), func(i int) bool { return slices.Contains(j.t.events[i].own(j.t), inc.name) }) {
		return
	}
	until := j.t.ended
	for i, step := range inc.steps {
		if step.Kind == aiops.TransitionRecoveryStarted && inc.when[i].After(at) {
			until = inc.when[i]
			break
		}
	}
	if until.Sub(inc.opened) < 15*time.Minute {
		return
	}
	done[inc.id] = true
	if !slices.ContainsFunc(j.h.told, func(item told) bool {
		return item.at.After(inc.opened.Add(-time.Minute)) && item.at.Before(until) && slices.Contains(item.all, inc.name)
	}) {
		j.wrong(wrongUnnamed, inc.subject, inc.opened, "同组 %s，%d 起", row.CoGroup.Kind, row.CoGroup.Size)
	}
}

func (j *randomJudge) judgeClaimTexts() {
	if sceneLanguage() != "zh" {
		return
	}
	for _, item := range j.h.told {
		if contradicts(item.title) {
			j.wrong(textBothWays, strings.Join(item.names, "、"), item.at, "%s", item.title)
		}
		inc := j.h.incident(item.incident)
		if inc == nil || !strings.Contains(inc.subject, "/service/") {
			continue
		}
		a := j.t.plan.app(inc.name)
		if a == nil || len(a.ops) > 0 {
			continue
		}
		usual := a.failing
		for _, name := range j.t.plan.callees(a.name) {
			usual += j.t.plan.app(name).failing
		}
		if m := usualFailing.FindStringSubmatch(item.title); m != nil && parseNumber(m[1])/100 > 3*usual+0.02 {
			j.wrong(textUsual, inc.subject, item.at, "写平时 %s%%，真的平时 %.2g%%：%s", m[1], a.failing*100, item.title)
		}
		if m := usualLatency.FindStringSubmatch(item.title); m != nil && a.jitter == 0 && len(a.uses) == 0 && !a.waits {
			wrote := parseNumber(m[1])
			if m[2] == "秒" {
				wrote *= 1000
			}
			if _, p95 := j.t.worst(a.name, j.t.broke, j.t.broke.Add(time.Minute)); wrote > 3*p95+50 {
				j.wrong(textUsual, inc.subject, item.at, "写平时最多 %.3g 毫秒，真的平时 %.3g：%s", wrote, p95, item.title)
			}
		}
	}
}

// contradicts 一句里又说好了、又说没好：说「全都好了」还列着没好的；或同一个名字既在「都好了：」后面、又在「还没好的：」后面
func contradicts(title string) bool {
	before, left, found := strings.Cut(title, "还没好的：")
	if !found {
		return false
	}
	_, over, _ := strings.Cut(before, "都好了：")
	over, _, _ = strings.Cut(over, "，一共坏了")
	return strings.Contains(before, "全都好了") || slices.ContainsFunc(strings.FieldsFunc(over, func(r rune) bool { return r == '、' || r == ' ' }), func(name string) bool { return strings.Contains(left, name) })
}
