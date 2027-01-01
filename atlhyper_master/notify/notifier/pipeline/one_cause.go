// one_cause.go 一个原因弄坏一片的几种（同一分钟一起坏的、共同的入口、共同的数据库或外部地址）合成的那一条，比别的组多几条规矩：
//   - 里面的都已经各自告诉过人的，合成时不再说一遍，好的时候合成一条说；之后里面又有没说过的坏到该告诉人，补一条说整件
//   - 说过之后又牵连进来的：第一次更重、或有一处还没有哪一条写到过它的名字时补一条，之后不再补
//   - 有的好了、有的十分钟还没好：说一次还剩谁。已经在里面的又坏得更重，它自己说（told_by_other.go）
//   - 整件好过之后只有一两个又坏的，不再当成一片：各说各的
package pipeline

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

var oneCauseCheck = map[string]string{
	model.CoGroupKindTogether: alert.CoGroupCheckTogether, model.CoGroupKindEntry: alert.CoGroupCheckEntry, model.CoGroupKindDependency: alert.CoGroupCheckDependency,
}

// note 从组员或组那一条的规则里认出是哪一种；几种都有的以「同一分钟一起坏的」为准
func (g *coGroupView) note(rule string) {
	if rule = cogroup.OneCauseRuleOf([]string{g.rule, rule}); rule != "" {
		g.oneCause, g.rule, g.shared = cogroup.KindOf(rule), rule, cogroup.SharedOf(rule)
	}
}

// sameRule 一组只有一条「一起坏的」规则，以最后到的为准：先归进来、之后没有再算进去的组员还带着旧的那一条
func (p *AlertPipeline) sameRule(group, rule string) {
	if !cogroup.IsOneCauseRule(rule) {
		return
	}
	for member, u := range p.coMembers {
		if u.group == group && u.rule != rule && cogroup.IsOneCauseRule(u.rule) {
			u.rule = rule
			p.coMembers[member] = u
		}
	}
}

// toldAs 这个组员的事已经告诉过人：它自己说过，或原来那一组说过
func (p *AlertPipeline) toldAs(member, group string) bool {
	for _, fingerprint := range []string{member, group} {
		if state := p.alerts[fingerprint]; state != nil && state.announced() {
			return true
		}
	}
	return false
}

// syncOneCause 维护这一片合成的那一条；返回 true 时这一轮已经处理完
func (p *AlertPipeline) syncOneCause(g *coGroupView, current *alertState, now time.Time, timing reoccurTiming) bool {
	firing := current != nil && current.alert.Status == alert.StatusFiring
	switch {
	case len(g.firing) == 0:
		return false // 都结束了：与别的组一样收尾
	case !firing && p.wasOver(g):
		return true
	case !firing:
		next := p.coGroupAlert(g)
		p.nameAll(g, &next)
		log.Info("一起坏的几处：通知合成一条", "group", g.fingerprint, "kind", g.oneCause, "members", len(g.subjects), "firing", len(g.firing))
		p.apply(next, now, timing)
		if state := p.alerts[g.fingerprint]; state != nil && p.allTold(g) { // 都各自说过了：不再说一遍
			state.alert.Details = withDetail(state.alert.Details, alert.DetailCoGroupUnsaid, "1")
			p.markTold(state, next.Severity, now)
		}
		return true
	}
	p.refreshOneCause(g, current, now)
	return true
}

// allTold 还在坏的每一个都已经告诉过人
func (p *AlertPipeline) allTold(g *coGroupView) bool {
	for _, state := range g.firing {
		if u, ok := p.coMembers[state.alert.Fingerprint]; !state.announced() && !(ok && u.told) {
			return false
		}
	}
	return true
}

// refreshOneCause 还在持续：人多了、有的好了时更新内容，该补说的补说
func (p *AlertPipeline) refreshOneCause(g *coGroupView, current *alertState, now time.Time) {
	before := current.alert
	next := p.coGroupAlert(g)
	for _, key := range []string{alert.DetailCoGroupNamed, alert.DetailCoGroupMore, alert.DetailCoGroupLeft, alert.DetailCoGroupUnsaid} {
		if v := before.Details[key]; v != "" {
			next.Details = withDetail(next.Details, key, v)
		}
	}
	next.Severity = alert.MaxSeverity(next.Severity, before.Severity) // 重的先好了，不说成变轻
	next.Kind, next.StartsAt = before.Kind, before.StartsAt
	if _, known := before.Details[alert.DetailCoGroupNamed]; !known { // 加这一项之前就说过的：当作每一处都写到过
		p.nameAll(g, &next)
	}
	var want alert.Kind
	more := before.Details[alert.DetailCoGroupMore] != "" // 补说过一次了
	if current.queued != nil && !more {                   // 还在分组里等着发：发出去的是最新的内容，这时候加进来的也写到了
		p.nameAll(g, &next)
	}
	switch heavier := p.heavierByJoined(g, current); {
	case !current.announced():
		p.nameAll(g, &next)
		if next.Severity.Rank() > before.Severity.Rank() && current.wantKind == "" && current.queued == nil {
			want = alert.KindFiring // 原来不到该告诉人的严重度
		}
	case before.Details[alert.DetailCoGroupUnsaid] != "" && !p.allTold(g): // 原来只说过其中几个，这才说得出整件
		want = alert.KindFiring
		next.Details = withDetail(next.Details, alert.DetailCoGroupUnsaid, "")
		p.nameAll(g, &next)
	case before.Details[alert.DetailCoGroupUnsaid] != "": // 整件还没说过，各自说过了
	case !heavier && (more || !p.unnamed(g, next)):
	case more:
		current.lastNotifiedSeverity = alert.MaxSeverity(current.lastNotifiedSeverity, next.Severity)
	default:
		want = alert.KindEscalated
		next.Details = withDetail(next.Details, alert.DetailCoGroupMore, "1")
	}
	if next.Details[alert.DetailCoGroupMore] != "" {
		markAdded(&next)
	}
	if left := g.parties.good; left > 0 && want == "" && current.announced() && before.Details[alert.DetailCoGroupLeft] == "" {
		want = alert.KindRepeat
		next.Details = withDetail(next.Details, alert.DetailCoGroupLeft, strconv.Itoa(left))
	}
	if want == "" && next.Severity == before.Severity && next.Summary == before.Summary && sameDetails(next.Details, before.Details) {
		return
	}
	next.Status, next.UpdatedAt, next.Labels = alert.StatusFiring, now, before.Labels
	if want == alert.KindEscalated {
		next.Kind, current.worsenedAt = want, now
		next.SinceTold(before, true)
	}
	current.alert = next
	if want != "" {
		current.wantKind, current.force = want, true
	}
	p.persist(current)
}

// nameAll 这一条里写到了现在的每一处：记下来，之后又牵连进来的才认得出
func (p *AlertPipeline) nameAll(g *coGroupView, a *alert.Alert) {
	named := map[string]bool{}
	for _, key := range g.parties.of {
		named[key] = true
	}
	a.Details = withDetail(a.Details, alert.DetailCoGroupNamed, strings.Join(sortedKeys(named), ","))
}

// unnamed 到了该告诉人的几处里，有没有哪一处还没有一条写到过它
func (p *AlertPipeline) unnamed(g *coGroupView, group alert.Alert) bool {
	named := strings.Split(group.Details[alert.DetailCoGroupNamed], ",")
	return slices.ContainsFunc(g.firing, func(state *alertState) bool {
		id := state.alert.Fingerprint
		key, counted := g.parties.of[id]
		return counted && !slices.Contains(named, key) && !state.announced() && !p.coMembers[id].told
	})
}

// markAdded 补说的那一条里，先前没写到过的几处标上是新来的
func markAdded(a *alert.Alert) {
	named := strings.Split(a.Details[alert.DetailCoGroupNamed], ",")
	facts, group := *a.SummaryFacts, *a.SummaryFacts.Group
	group.Parties = slices.Clone(group.Parties)
	for i := range group.Parties {
		group.Parties[i].Added = !slices.Contains(named, aiops.AppKey(group.Parties[i].Subject))
	}
	facts.Group = &group
	a.Say(facts)
}

// heavierByJoined 上一次说过之后牵连进来的里，有比那时说的更重的
func (p *AlertPipeline) heavierByJoined(g *coGroupView, current *alertState) bool {
	for _, state := range g.firing {
		if u, ok := p.coMembers[state.alert.Fingerprint]; ok && u.joinedAt.After(current.changeToldAt) && state.alert.Severity.Rank() > current.lastNotifiedSeverity.Rank() {
			return true
		}
	}
	return false
}

// lastEnded 里面最后一个好了的是什么时候（按各起事件记下的结束）；有还没记下的为 nil，按现在算
func (p *AlertPipeline) lastEnded(g *coGroupView) *time.Time {
	var last time.Time
	for member := range g.subjects {
		row := p.incidentRow(strings.TrimPrefix(member, alert.IncidentFingerprint("")))
		if row == nil || isActiveIncident(row) || row.DurationS <= 0 {
			return nil
		}
		if at := row.StartedAt.Add(time.Duration(row.DurationS) * time.Second); at.After(last) {
			last = at
		}
	}
	if last.IsZero() {
		return nil
	}
	return &last
}

// wasOver 这一片整件好过、现在又坏的不到 model.TogetherMinPlaces 个：各说各的
func (p *AlertPipeline) wasOver(g *coGroupView) bool {
	over, known := p.oneCauseOver[g.fingerprint]
	if !known {
		ctx, cancel := p.storeContext()
		defer cancel()
		row, err := p.repos.Alerts.Get(ctx, g.fingerprint)
		if err != nil {
			log.Error("读这一片以前的告警失败，照没好过算", "group", g.fingerprint, "err", err)
			return false
		}
		over = row != nil && row.Status == string(alert.StatusResolved)
	}
	if over && len(g.firing) >= model.TogetherMinPlaces { // 又坏了一片
		over = false
		for member := range g.subjects {
			if state := p.alerts[member]; state == nil || state.alert.Status != alert.StatusFiring {
				delete(g.subjects, member) // 这一次没坏的不算进去
			}
		}
	}
	p.oneCauseOver[g.fingerprint] = over
	return over
}

func sameDetails(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
