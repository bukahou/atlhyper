// together.go 少说几条：一串一起坏的，好的时候攒成一条；刚说过、只是严重度又升了一档的，不再说一遍
package pipeline

import (
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	// togetherWait 归在同一个源头下的几条各自说过，先好的等后好的多久；到了还有没好的，先说已经好的、写上还剩谁
	togetherWait = 10 * time.Minute
	// onlyHeavierWithin 说过之后这么久以内只是变重、出的还是同一件事，不另发
	onlyHeavierWithin = 10 * time.Minute
	// newsRatio 错误率、延迟这些数翻了这么多倍，算有新的情况
	newsRatio = 2
)

// party 与这一条归在同一个源头下过的（含源头自己）、这次持续告诉过人的另外几条
func (p *AlertPipeline) party(state *alertState) (others []*alertState) {
	own, seen := state.alert.Fingerprint, map[string]bool{}
	for root, impacts := range p.rootImpacts {
		if _, under := impacts[own]; !under && root != own {
			continue
		}
		seen[root] = true
		for child := range impacts {
			seen[child] = true
		}
	}
	delete(seen, own)
	for _, fingerprint := range sortedKeys(seen) {
		if other := p.alerts[fingerprint]; other != nil && other.announced() {
			others = append(others, other)
		}
	}
	return append(others, p.spokenSources(state)...)
}

// holdForParty 这一条好了，一起坏的还有说过的没好、或也在等着说好了：先不说，等着攒成一条
func (p *AlertPipeline) holdForParty(state *alertState, now time.Time) bool {
	if len(p.party(state)) == 0 {
		return false
	}
	state.resolveHeldUntil = now.Add(togetherWait)
	return true
}

// waitsForParty 压着的这条恢复现在还不能说：反复的等稳定期满；等别人一起好的，等到都好了，或等满为止
func (p *AlertPipeline) waitsForParty(state *alertState, now time.Time) bool {
	if !now.Before(state.resolveHeldUntil) {
		return false
	}
	return state.reoccurrences > 0 || slices.ContainsFunc(p.party(state), func(other *alertState) bool { return other.alert.Status == alert.StatusFiring })
}

// releaseTogether 这一条可以说好了：一起坏的里也能说了的，由一条说完（源头的那一条；源头没说过、还没好的，由最早坏的那条），
// 其余的不另发，写在它的影响对象里。收件人不全一样的各说各的
func (p *AlertPipeline) releaseTogether(state *alertState, now time.Time) {
	ready := []*alertState{state}
	for _, other := range p.party(state) {
		if other.alert.Status == alert.StatusResolved && !other.resolveHeldUntil.IsZero() && (other.reoccurrences < 1 || !now.Before(other.resolveHeldUntil)) {
			ready = append(ready, other)
		}
	}
	lead := ready[0]
	for _, one := range ready[1:] {
		if leads, leadLeads := p.rootImpacts[one.alert.Fingerprint] != nil, p.rootImpacts[lead.alert.Fingerprint] != nil; leads != leadLeads {
			if leads {
				lead = one
			}
		} else if one.alert.StartsAt.Before(lead.alert.StartsAt) {
			lead = one
		}
	}
	for _, one := range ready {
		one.resolveHeldUntil = time.Time{}
		if one == lead || !p.reaches(lead, one) {
			one.wantKind = alert.KindResolved
			p.persist(one)
			continue
		}
		p.noteUnder(lead, one)
		p.finalize(one)
	}
	for _, other := range p.party(state) { // 还没好的也写上
		if other.alert.Status == alert.StatusFiring {
			p.noteUnder(lead, other)
			if !other.announced() { // 由这一条替它说过的源头：这一条好了，写上还没好的是它
				p.markTold(other, other.alert.Severity, now)
			}
		}
	}
}

// noteUnder 这一条写进 lead 的影响对象里；关联里已经记了主体的不改
func (p *AlertPipeline) noteUnder(lead, one *alertState) {
	if p.rootImpacts[lead.alert.Fingerprint][one.alert.Fingerprint] == "" {
		p.rememberImpact(linkUpdate{root: lead.alert.Fingerprint, child: one.alert.Fingerprint, subject: one.alert.Label(alert.LabelSubject)})
	}
}

// onlyHeavier 刚说过，这次只是严重度又升了一档：出的还是同一件事、没有更坏，并且该收到的人上一条都收到了
func (p *AlertPipeline) onlyHeavier(state *alertState, now time.Time) bool {
	if !state.announced() || state.toldFacts == nil || now.Sub(state.changeToldAt) >= onlyHeavierWithin || hasNews(state.toldFacts, state.alert.SummaryFacts) {
		return false
	}
	before := state.alert
	before.Severity = state.lastNotifiedSeverity
	told := p.current.route(&before).Receivers
	return !slices.ContainsFunc(p.current.route(&state.alert).Deliverable(), func(r *database.NotifyReceiver) bool {
		return !slices.ContainsFunc(told, func(t *database.NotifyReceiver) bool { return t.Enabled && t.ID == r.ID })
	})
}

// hasNews 与上次告诉人的比，有没有新的情况：换了问题、能用的副本又少了、又被终止了、数翻了倍
func hasNews(told, now *alert.SummaryFacts) bool {
	if now == nil || now.Inner != nil || told.Inner != nil || now.Code == alert.SummaryGroup {
		return true
	}
	if (told.Problem == nil) != (now.Problem == nil) || told.Problem != nil && (told.Problem.Signal != now.Problem.Signal || told.Problem.Reason != now.Problem.Reason) {
		return true
	}
	if told.Problem != nil && told.Problem.Usual.Alone() != "" && now.Problem.Usual.Alone() == "" { // 先说的只是一个接口慢，现在整个服务都慢了
		return true
	}
	if told.Serving != nil && now.Serving != nil && now.Serving.Available < told.Serving.Available {
		return true
	}
	if a, b := newKill(told.MemoryKill), newKill(now.MemoryKill); (a == nil) != (b == nil) || a != nil && (b.Restarts > a.Restarts || a.Back && !b.Back) {
		return true
	}
	before, unit, known := numberOf(told)
	current, _, still := numberOf(now)
	if !known || !still {
		return false
	}
	if unit == aiops.UsualPerMinute { // 请求量是少了才更坏
		return current*newsRatio <= before && current < before
	}
	return current >= before*newsRatio && current > before
}

// newKill 被终止的那一次；反复重启时顺带写明为什么的不算又一次
func newKill(k *aiops.MemoryKill) *aiops.MemoryKill {
	if k != nil && k.Looping {
		return nil
	}
	return k
}

// numberOf 那一句里主要的数
func numberOf(f *alert.SummaryFacts) (float64, aiops.UsualUnit, bool) {
	switch p := f.Problem; {
	case f.Condition != nil:
		return f.Condition.Value, "", f.Condition.Op != aiops.ConditionOpBelow
	case p != nil && p.Usual != nil && p.Usual.Now != nil:
		return *p.Usual.Now, p.Usual.Unit, true
	case p != nil && p.Level != nil:
		return p.Level.Now, p.Level.Unit, true
	}
	return 0, "", false
}

// noteTogether 恢复的那一句写上一起坏的另外几个怎样了
func noteTogether(a *alert.Alert, recovered, left []string) {
	if a.SummaryFacts == nil {
		return
	}
	facts := *a.SummaryFacts
	sort.Strings(left)
	facts.Together, facts.Left = len(recovered), left
	a.Say(facts)
}

// saidWithOthers 请求少到只剩一部分的这一个服务，与同一刻一起少的另外几个合在「请求都只剩几成」那一条里说；一个请求都没有的照样自己说
func (p *AlertPipeline) saidWithOthers(state *alertState) bool {
	facts, together := state.alert.SummaryFacts, p.alerts[alert.SamplingFingerprint(state.alert.ClusterID)]
	if facts == nil || facts.Problem == nil || facts.Problem.Signal != aiops.SignalRequestDrop || facts.Problem.Reason != aiops.ReasonFewRequests || state.announced() {
		return false
	}
	said := together != nil && together.alert.Status == alert.StatusFiring && together.alert.SummaryFacts != nil && together.alert.SummaryFacts.Code == alert.SummaryRequestsFewer &&
		p.spokenFor(together) && p.reaches(together, state) && state.alert.StartsAt.Sub(together.alert.StartsAt).Abs() < aiops.RootLongBefore
	if said {
		state.rootCovered = true // 那一条收掉之后也不补发
	}
	return said
}
