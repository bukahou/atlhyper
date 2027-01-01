package atlhyper_master_v2

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 判定自己站不站得住：拿一份全对的，一次改坏一处，该报的那一种要报出来；没改坏时一种都不报

// madeUp 一份全对的：alder 没就绪、birch 变慢，同一分钟，各是各的，各说各的；cedar 发了一版好的，dahlia 发了一版会报错的
func madeUp() (*randomTruth, *randomHistory) {
	broke := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	at := func(minutes float64) time.Time { return broke.Add(time.Duration(minutes * float64(time.Minute))) }
	app := func(name string) randomApp {
		return randomApp{ns: "shop", name: name, want: 2, medianMs: 50, spread: 0.5, direct: 5, failing: 0.001}
	}
	plan := &randomPlan{seed: lastMoreSeed + 1, nodes: 2, lasts: 4 * time.Hour, apps: []randomApp{app("alder"), app("birch"), app("cedar"), app("dahlia")}}
	event := func(e randomEvent) *liveEvent {
		return &liveEvent{randomEvent: e, from: broke.Add(e.at), to: broke.Add(e.at + e.lasts)}
	}
	t := &randomTruth{plan: plan, broke: broke, ended: at(240), apps: map[string][]truthSample{}, events: []*liveEvent{
		event(randomEvent{kind: faultUnready, target: "alder", pods: 2, at: 10 * time.Minute, lasts: 40 * time.Minute}),
		event(randomEvent{kind: faultSlow, target: "birch", amount: 6, at: 11 * time.Minute, lasts: 40 * time.Minute}),
		event(randomEvent{kind: calmRelease, target: "cedar", at: 100 * time.Minute, lasts: 2 * time.Minute}),
		event(randomEvent{kind: faultNewWorse, reason: "报错", amount: 0.3, target: "dahlia", at: 100 * time.Minute, lasts: 60 * time.Minute}),
	}}
	for m := 0.0; m < 240; m += 0.5 {
		for _, a := range plan.apps {
			s := truthSample{at: at(m), alive: 2, want: 2, failing: 0.001, slower: 1, coming: 5, usual: 5, seen: 1}
			switch {
			case a.name == "alder" && m >= 10 && m < 50:
				s.alive, s.failing = 0, 1
			case a.name == "birch" && m >= 11 && m < 51:
				s.slower = 6
			case a.name == "dahlia" && m >= 101 && m < 160:
				s.failing, s.newer = 0.301, 1
			}
			t.apps[a.name] = append(t.apps[a.name], s)
		}
	}
	incident := func(id, subject string, from, to float64) *pastIncident {
		return &pastIncident{id: id, subject: subject, name: nameOf(subject), opened: at(from), when: []time.Time{at(from), at(to)},
			steps: []aiops.IncidentTransition{{Kind: aiops.TransitionCreated, Severity: "high"}, {Kind: aiops.TransitionRecoveryStarted, Severity: "high"}}}
	}
	h := &randomHistory{incidents: []*pastIncident{incident("inc-a", "shop/deployment/alder", 12, 60), incident("inc-b", "shop/service/birch@prod", 22, 61)}}
	say := func(m float64, id, title string, names ...string) {
		h.messages++
		h.told = append(h.told, told{at: at(m), message: h.messages, incident: id, title: title, names: names, all: names})
	}
	say(13, "inc-a", "[east] 高 · Deployment shop/alder · 容器没就绪", "alder")
	say(24, "inc-b", "[east] 中 · 服务 shop/birch · P95 700 毫秒", "birch")
	t.looks = []claimLook{{at(30), []*aiops.Incident{{ID: "inc-a", Subject: "shop/deployment/alder"}, {ID: "inc-b", Subject: "shop/service/birch@prod"}}}}
	t.releases = map[string]*saidRelease{
		"r1 cedar":  {app: "cedar", at: at(100), said: []releaseWord{{at: at(116), outcome: model.ReleaseOutcome{State: model.ReleaseFineSoFar}}}},
		"r2 dahlia": {app: "dahlia", at: at(100), said: []releaseWord{{at: at(116), outcome: model.ReleaseOutcome{State: model.ReleaseStillWorse, Worse: []model.ReleaseWorseMetric{{Metric: "errorPct", After: 28}}}}}},
	}
	return t, h
}

func TestClaimJudge_ReportsWhatIsWrong(t *testing.T) {
	together := func(ids ...string) *aiops.IncidentCoGroup {
		g := &aiops.IncidentCoGroup{ID: ids[0], Kind: model.CoGroupKindTogether, Size: len(ids)}
		for _, id := range ids {
			g.Members = append(g.Members, aiops.IncidentLinkRef{IncidentID: id})
		}
		return g
	}
	for _, c := range []struct {
		wrong string // 空 = 一种都不该报
		spoil func(truth *randomTruth, h *randomHistory)
	}{
		{"", func(*randomTruth, *randomHistory) {}},
		{wrongJoined, func(truth *randomTruth, _ *randomHistory) {
			truth.looks[0].rows = []*aiops.Incident{{ID: "inc-a", Subject: "shop/deployment/alder", CoGroup: together("inc-a", "inc-b")}}
		}},
		{wrongApart, func(truth *randomTruth, h *randomHistory) { // 其实是同一件事弄坏的两处
			truth.events[0].kind, truth.events[0].also = faultSpread, []string{"birch"}
			truth.events = slices.Delete(truth.events, 1, 2)
		}},
		{wrongBlamed, func(truth *randomTruth, _ *randomHistory) {
			truth.looks[0].rows[1].Blamed = &aiops.DependencyBlame{Kind: aiops.SharedDatabase, Name: "mysql:orders"}
		}},
		{wrongUnnamed, func(truth *randomTruth, h *randomHistory) {
			truth.looks[0].rows = []*aiops.Incident{{ID: "inc-a", Subject: "shop/deployment/alder", CoGroup: together("inc-a", "inc-b")}}
			h.told = h.told[:1]
		}},
		{wrongLeft, func(truth *randomTruth, h *randomHistory) { // 一起坏的二十分钟好了，alder 自己的还有二十分钟
			spread := *truth.events[0]
			spread.kind, spread.also, spread.to = faultSpread, []string{"cedar"}, spread.from.Add(20*time.Minute)
			truth.events = append(truth.events, &spread)
			h.told[0].all = []string{"alder", "cedar"}
		}},
		{wrongBlind, func(truth *randomTruth, _ *randomHistory) {
			truth.events = append(truth.events, &liveEvent{randomEvent: randomEvent{kind: gapWrites}, from: truth.broke.Add(3 * time.Hour), to: truth.broke.Add(3*time.Hour + 30*time.Minute)})
		}},
		{wrongAccused, func(truth *randomTruth, _ *randomHistory) {
			truth.releases["r1 cedar"].said[0].outcome.State = model.ReleaseStillWorse
		}},
		{wrongExcused, func(truth *randomTruth, _ *randomHistory) {
			truth.releases["r2 dahlia"].said[0].outcome = model.ReleaseOutcome{State: model.ReleaseFine}
		}},
		{wrongFigures, func(truth *randomTruth, _ *randomHistory) {
			truth.releases["r2 dahlia"].said[0].outcome.Worse[0].After = 80
		}},
		{wrongShipQuiet, func(truth *randomTruth, _ *randomHistory) {
			truth.events[3].kind = faultNewSilent
			truth.releases["r2 dahlia"].said[0].outcome = model.ReleaseOutcome{State: model.ReleaseFewSamples}
		}},
		{textBothWays, func(_ *randomTruth, h *randomHistory) {
			h.told[1].title = "[east] 好了 · 服务 shop/birch · 全都好了，还没好的：全集群的错误日志"
		}},
		{textBothWays, func(_ *randomTruth, h *randomHistory) { // 说好了的那几个里，有一个又写在还没好的里
			h.told[1].title = "[east] 好了 · 一起坏的 2 个应用都好了：birch、cedar，一共坏了 5 分钟，还没好的：服务 shop/cedar"
		}},
		{textUsual, func(_ *randomTruth, h *randomHistory) {
			h.told[1].title = "[east] 高 · 服务 shop/birch · 54% 的请求失败，平时 23%"
		}},
	} {
		truth, h := madeUp()
		c.spoil(truth, h)
		j := &randomJudge{truth, h, &randomVerdict{unclear: map[string]int{}}}
		j.judgeClaims()
		got := slices.DeleteFunc(j.v.kinds(), func(kind string) bool { return !slices.Contains(claimWrongs, kind) })
		if c.wrong == "" && len(got) > 0 || c.wrong != "" && !slices.Contains(got, c.wrong) {
			t.Errorf("改坏「%s」，报的是 %v：%+v", c.wrong, got, j.v.findings)
		}
	}
}
