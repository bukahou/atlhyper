// one_cause.go 一个原因弄坏一片的几种（同一分钟一起坏的、共同的入口、共同的数据库或外部地址）合成的那一条，比别的组多几条规矩：
//   - 里面的都已经各自告诉过人的，合成时不再说一遍，好的时候合成一条说；之后里面又有没说过的坏到该告诉人，补一条说整件
//   - 说过之后又牵连进来的：第一次更重、或多了一倍以上时补一条，之后不再补
//   - 有的好了、有的十分钟还没好：说一次还剩谁。已经在里面的又坏得更重，它自己说（told_by_other.go）
//   - 整件好过之后只有一两个又坏的，不再当成一片：各说各的
package pipeline

import (
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

const (
	// moreAtLeast 说过之后又多了这么多个、并且多了一倍以上，才算牵连明显变多
	moreAtLeast = 3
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
		next.Details = withDetail(next.Details, alert.DetailCoGroupTold, strconv.Itoa(len(g.subjects)))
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
	for _, key := range []string{alert.DetailCoGroupTold, alert.DetailCoGroupMore, alert.DetailCoGroupLeft, alert.DetailCoGroupUnsaid} {
		if v := before.Details[key]; v != "" {
			next.Details = withDetail(next.Details, key, v)
		}
	}
	next.Severity = alert.MaxSeverity(next.Severity, before.Severity) // 重的先好了，不说成变轻
	next.Kind, next.StartsAt = before.Kind, before.StartsAt
	size := len(g.subjects)
	told, _ := strconv.Atoi(before.Details[alert.DetailCoGroupTold])
	var want alert.Kind
	switch heavier := p.heavierByJoined(g, current); {
	case !current.announced():
		next.Details = withDetail(next.Details, alert.DetailCoGroupTold, strconv.Itoa(size))
		if next.Severity.Rank() > before.Severity.Rank() && current.wantKind == "" && current.queued == nil {
			want = alert.KindFiring // 原来不到该告诉人的严重度
		}
	case before.Details[alert.DetailCoGroupUnsaid] != "" && !p.allTold(g): // 原来只说过其中几个，这才说得出整件
		want = alert.KindFiring
		next.Details = withDetail(withDetail(next.Details, alert.DetailCoGroupUnsaid, ""), alert.DetailCoGroupTold, strconv.Itoa(size))
	case !heavier && !(size >= told+moreAtLeast && size > 2*told):
	case before.Details[alert.DetailCoGroupMore] != "": // 补说过一次了
		current.lastNotifiedSeverity = alert.MaxSeverity(current.lastNotifiedSeverity, next.Severity)
	default:
		want = alert.KindEscalated
		next.Details = withDetail(withDetail(next.Details, alert.DetailCoGroupMore, "1"), alert.DetailCoGroupTold, strconv.Itoa(size))
	}
	if left := p.leftOf(g, current, now); len(left) > 0 {
		facts := *next.SummaryFacts
		group := *facts.Group
		group.Recovered, group.Targets = size-len(left), left[:min(len(left), coGroupTargetLimit)]
		facts.Group = &group
		next.Say(facts)
		if want == "" && current.announced() && before.Details[alert.DetailCoGroupLeft] == "" {
			want = alert.KindRepeat
			next.Details = withDetail(next.Details, alert.DetailCoGroupLeft, strconv.Itoa(len(left)))
		}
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

// leftOf 有的已经好了满 togetherWait、有的还没好时，还没好的是谁（实体键或域名，按名字排）；还不该说的为空
func (p *AlertPipeline) leftOf(g *coGroupView, current *alertState, now time.Time) []string {
	var firstRecovered time.Time
	stillBad := &coGroupView{subjects: map[string]string{}}
	for member, subject := range g.subjects {
		row := p.incidentRow(strings.TrimPrefix(member, alert.IncidentFingerprint("")))
		if row == nil || isActiveIncident(row) && !p.incidentClearing(row) {
			stillBad.subjects[member] = subject
			continue
		}
		if at := row.StartedAt.Add(time.Duration(row.DurationS) * time.Second); row.DurationS > 0 && (firstRecovered.IsZero() || at.Before(firstRecovered)) {
			firstRecovered = at
		}
	}
	if len(stillBad.subjects) == 0 || len(stillBad.subjects) == len(g.subjects) || firstRecovered.IsZero() || now.Sub(firstRecovered) < togetherWait {
		return nil
	}
	return p.coGroupTargets(stillBad)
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
