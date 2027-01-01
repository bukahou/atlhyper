package pipeline

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// parties.go 一个原因弄坏一片：里面真的坏了的是哪几处、各是什么毛病。同一个应用的工作负载、服务算一处；
// 从外面打不开的网址另记：背后坏了的那个应用也算进来，它自己的那一起常常晚几十秒才开

// partiesListed 合成的那一条里最多逐个记几处
const partiesListed = 20

// groupParties 一片里坏了的各处
type groupParties struct {
	apps  []alert.GroupParty // 重的在前，同样重的按名字
	hosts []string           // 还打不开的网址；back 又打得开了的
	back  []string
	// good 已经好了满 togetherWait、可以说还剩谁的：好了几处；还不该说的为 0
	good int
	// of 组员 → 它算在哪一处（aiops.AppKey，或只看得到的那个网址）
	of map[string]string
}

// partiesOf 这一片里坏了的各处现在怎样
func (p *AlertPipeline) partiesOf(g *coGroupView, now time.Time) groupParties {
	type member struct {
		subject, host string
		happened      *aiops.Happened
		good          bool
	}
	found := groupParties{of: map[string]string{}}
	var firstGood time.Time
	members := map[string]member{}
	for _, id := range sortedKeys(g.subjects) {
		state, row := p.alerts[id], p.incidentRow(strings.TrimPrefix(id, alert.IncidentFingerprint("")))
		m := member{subject: cmp.Or(g.subjects[id], strings.TrimPrefix(id, alert.IncidentFingerprint("")))}
		m.happened, m.host = happenedOf(row, state)
		switch {
		case aiops.IsClusterLogs(m.subject):
			continue // 跟着来的
		case row != nil:
			m.good = !isActiveIncident(row) || p.incidentClearing(row)
			if at := row.StartedAt.Add(time.Duration(row.DurationS) * time.Second); m.good && row.DurationS > 0 && (firstGood.IsZero() || at.Before(firstGood)) {
				firstGood = at
			}
		default:
			m.good = state != nil && state.alert.Status == alert.StatusResolved
		}
		members[id] = m
	}
	index, worst, bad := map[string]int{}, map[string]alert.Severity{}, map[string]bool{}
	note := func(id, key string) {
		found.of[id] = key
		bad[key] = bad[key] || !members[id].good
		if state := p.alerts[id]; state != nil && state.alert.Status == alert.StatusFiring {
			worst[key] = alert.MaxSeverity(worst[key], state.alert.Severity)
		}
	}
	for _, id := range sortedKeys(members) {
		m := members[id]
		if m.host != "" {
			continue
		}
		key, party := aiops.AppKey(m.subject), alert.GroupParty{Subject: m.subject, Trouble: aiops.TroubleOf(m.happened), Good: m.good}
		if i, had := index[key]; !had {
			index[key], found.apps = len(found.apps), append(found.apps, party)
		} else if one := &found.apps[i]; one.Good && !party.Good || one.Good == party.Good && isService(one.Subject) {
			*one = party // 还坏着的、工作负载的那一起说得更清楚
		}
		note(id, key)
	}
	for _, id := range sortedKeys(members) {
		m := members[id]
		if m.host == "" {
			continue
		}
		key := m.host
		if behind := m.happened; behind != nil && behind.Behind != nil {
			if key = aiops.AppKey(behind.Behind.Subject); found.app(key) == nil { // 它自己的那一起还没开
				found.apps = append(found.apps, alert.GroupParty{Subject: behind.Behind.Subject, Trouble: aiops.TroubleDown, Good: m.good})
			}
		} else if root := g.subjects[p.inhibitors[id].root]; root != "" && found.app(aiops.AppKey(root)) != nil {
			key = aiops.AppKey(root)
		}
		if note(id, key); m.good {
			found.back = append(found.back, m.host)
		} else {
			found.hosts = append(found.hosts, m.host)
		}
	}
	found.hosts = slices.Compact(slices.Sorted(slices.Values(found.hosts)))
	found.back = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(found.back))), func(host string) bool { return slices.Contains(found.hosts, host) })
	slices.SortStableFunc(found.apps, func(a, b alert.GroupParty) int {
		_, _, x := aiops.SplitEntityKey(a.Subject)
		_, _, y := aiops.SplitEntityKey(b.Subject)
		return cmp.Or(cmp.Compare(worst[aiops.AppKey(b.Subject)].Rank(), worst[aiops.AppKey(a.Subject)].Rank()), strings.Compare(x, y), strings.Compare(a.Subject, b.Subject))
	})
	anyBad := slices.Contains(slices.Collect(maps.Values(bad)), true)
	if anyBad && !firstGood.IsZero() && now.Sub(firstGood) >= togetherWait {
		for key, still := range bad {
			if !still && (len(found.apps) == 0) == (found.app(key) == nil) {
				found.good++
			}
		}
	}
	return found
}

// describeParties 看一遍这一片里坏了的各处，把几处、是哪几处写进详情
func (p *AlertPipeline) describeParties(g *coGroupView, representative string, details map[string]string) {
	g.parties, g.call = p.partiesOf(g, p.now()), nil
	keys := g.parties.keys()
	if g.oneCause == model.CoGroupKindEntry && len(g.parties.hosts)+len(g.parties.back) > 0 { // 标题数的是打不开的网址
		details[alert.DetailCoGroupSize] = strconv.Itoa(len(g.parties.hosts) + len(g.parties.back))
	} else {
		details[alert.DetailCoGroupSize] = strconv.Itoa(g.parties.size())
	}
	details[alert.DetailCoGroupTargetKeys] = strings.Join(keys[:min(len(keys), partiesListed)], ",")
	details[alert.DetailCoGroupTargets] = alert.GroupTargetsText(wording.Of(wording.Default), keys[:min(len(keys), coGroupTargetLimit)], len(keys))
	if g.oneCause != model.CoGroupKindDependency {
		return
	}
	row := p.incidentRow(representative)
	if row == nil {
		return
	}
	if b := aiops.ParseBlame(row.BlamedJSON); b != nil {
		g.call = &alert.GroupCall{Failing: b.Failing, Now: b.NowMs, Usual: b.UsualMs}
		details[alert.DetailCoGroupHow] = alert.CoGroupHowSlow
		if b.Failing {
			g.call.Now, g.call.Usual, details[alert.DetailCoGroupHow] = b.NowErrorPct, b.UsualErrorPct, alert.CoGroupHowFailing
		}
	}
}

// app 哪一处；没有为 nil
func (g *groupParties) app(key string) *alert.GroupParty {
	for i := range g.apps {
		if aiops.AppKey(g.apps[i].Subject) == key {
			return &g.apps[i]
		}
	}
	return nil
}

// happenedOf 这个组员出了什么事：先看事件现在记着的，读不到时看它的告警；从外面打不开的另给是哪个域名
func happenedOf(row *database.AIOpsIncident, state *alertState) (h *aiops.Happened, host string) {
	if row != nil {
		record := aiops.ParseHappenedRecord(row.HappenedJSON)
		h, host = cmp.Or(record.Latest, record.Worst), row.DetectorTarget
	}
	if state == nil {
		return h, host
	}
	host = cmp.Or(host, state.alert.Details[alert.DetailProbeHost])
	if f := state.alert.SummaryFacts; h == nil && f != nil {
		h = &aiops.Happened{At: f.At, Problem: f.Problem, MemoryKill: f.MemoryKill, Condition: f.Condition, Detector: f.Detector, Serving: f.Serving, Behind: f.Behind}
	}
	return h, host
}

// notParties 去掉合成的那一条里已经写到了的：同一个应用的服务、入口不再另算一个
func notParties(a *alert.Alert, subjects []string) []string {
	if a.SummaryFacts == nil || a.SummaryFacts.Group == nil || len(a.SummaryFacts.Group.Parties) == 0 {
		return subjects
	}
	return slices.DeleteFunc(slices.Clone(subjects), func(subject string) bool {
		return aiops.IsClusterLogs(subject) || slices.ContainsFunc(a.SummaryFacts.Group.Parties, func(p alert.GroupParty) bool { return aiops.AppKey(p.Subject) == aiops.AppKey(subject) })
	})
}

func isService(subject string) bool {
	_, typ, _ := aiops.SplitEntityKey(subject)
	return typ == "service"
}

// size 一共坏了几处：几个应用；只看得到打不开的网址时是几个网址
func (g *groupParties) size() int {
	if len(g.apps) > 0 {
		return len(g.apps)
	}
	return len(g.hosts) + len(g.back)
}

// keys 各处的实体键与网址
func (g *groupParties) keys() []string {
	keys := make([]string, 0, len(g.apps)+len(g.hosts))
	for _, one := range g.apps {
		keys = append(keys, one.Subject)
	}
	return append(append(keys, g.hosts...), g.back...)
}

// facts 写进合成的那一条
func (g *groupParties) facts(facts *alert.GroupFacts) {
	troubles := make([]aiops.Trouble, len(g.apps))
	for i, one := range g.apps {
		troubles[i] = one.Trouble
	}
	facts.Parties, facts.Hosts, facts.HostsBack, facts.Alike, facts.Recovered = g.apps, g.hosts, g.back, aiops.AlikeTroubles(troubles), g.good
}
