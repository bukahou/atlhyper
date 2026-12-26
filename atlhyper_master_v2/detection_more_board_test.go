package atlhyper_master_v2

import (
	"fmt"
	"slices"
	"strings"
)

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
