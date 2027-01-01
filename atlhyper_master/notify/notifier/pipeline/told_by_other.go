// atlhyper_master_v2/notifier/pipeline/told_by_other.go
// 「由别人替它说」（源头、近处的上游、组、集群失联）什么时候成立：替它说的那一条真的发出去过（或正要发），并且那时它已经坏成现在这样，
// 收到那一条的人里有它自己该发到的每一个。做不到就自己说
package pipeline

import (
	"time"

	"slices"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// worsened 它自己坏到现在这样的时刻。没记过的（加这一项之前落库的）按开始时刻
func (s *alertState) worsened() time.Time { return firstSet(s.worsenedAt, s.alert.StartsAt) }

// lastTold 这次持续最近一次把变化告诉人的时刻与那时的严重度；重复提醒说的是老事，不算。没说过时 ok 为假。
// 反复出现、离上一条不到间隔而没再发的，算上一条「反复出现」说过它
func (s *alertState) lastTold() (at time.Time, severity alert.Severity, ok bool) {
	switch {
	case s.announced():
		return firstSet(s.changeToldAt, s.alert.StartsAt), s.lastNotifiedSeverity, true
	case s.reoccurrences >= 2 && !s.reoccurNotifiedAt.IsZero():
		return s.reoccurNotifiedAt, s.alert.Severity, true
	}
	return time.Time{}, "", false
}

// aboutToTell 有一条变化正要告诉人：等着路由，或已在分组里等着发
func (p *AlertPipeline) aboutToTell(state *alertState) bool {
	kind := state.wantKind
	if kind == "" && state.queued != nil && p.groups[*state.queued] != nil {
		kind = p.groups[*state.queued].pending[state.alert.Fingerprint]
	}
	return kind != "" && kind != alert.KindRepeat && kind != alert.KindResolved
}

// spokenFor teller 这一条说过，或正要说（没说过、也说不出去的：不到最低严重度、被静默、没有接收人、自己正由别人替它说着）
func (p *AlertPipeline) spokenFor(teller *alertState) bool {
	_, _, told := teller.lastTold()
	return told || p.aboutToTell(teller)
}

// reaches teller 那一条发到的人里，有没有 state 自己该发到的每一个（按现在的规则）。规则按严重度、来源分接收人时，
// 源头发给了甲，受影响的该发给乙，乙一条都没收到，不能算说过。state 本来就不会发给谁的，算有
func (p *AlertPipeline) reaches(teller, state *alertState) bool {
	if p.current == nil || teller == state {
		return true
	}
	theirs := p.current.route(&teller.alert).Receivers
	return !slices.ContainsFunc(p.current.route(&state.alert).Deliverable(), func(r *database.NotifyReceiver) bool {
		return !slices.ContainsFunc(theirs, func(t *database.NotifyReceiver) bool { return t.Enabled && t.ID == r.ID })
	})
}

// tellsFor teller 这一条能不能替 state 说。发不到该收到的人的不能（reaches）；没说过、也不是正要说的不能；说过之后 state 才变坏的，两种不能：
// 隔了 aiops.RootLongBefore 以上（收到的人不知道又坏了一个）；比 teller 那时说的还重（看那一条的人想不到）。
// state 自己说过的，只看 teller 第一次说的时刻：teller 之后再说几次，它照样接着自己说，不然它的恢复没人说
func (p *AlertPipeline) tellsFor(teller, state *alertState) bool {
	if !p.reaches(teller, state) {
		return false
	}
	told, severity, ok := teller.lastTold()
	if !ok {
		return p.aboutToTell(teller)
	}
	if state.announced() {
		told = firstSet(teller.firstToldAt, told)
	} else if p.aboutToTell(teller) {
		return true
	}
	worsened := state.worsened()
	if worsened.After(told) && state.alert.Severity.Rank() > severity.Rank() {
		return false
	}
	return worsened.Sub(told) < aiops.RootLongBefore
}

// heldByGroup 它归在一组里、由组的那一条替它说。组的那一条说不出去、或说过很久之后它才变坏的，它自己说
func (p *AlertPipeline) heldByGroup(state *alertState) bool {
	fingerprint := p.coGroupOf(state)
	if fingerprint == "" || p.oneCauseOver[fingerprint] {
		return false
	}
	group := p.alerts[fingerprint] // 没有 = 下一轮就建（见 syncCoGroups），或整组已经结束
	return group == nil || group.alert.Status != alert.StatusFiring || state.alert.Status != alert.StatusFiring || p.tellsFor(group, state)
}

func firstSet(at, otherwise time.Time) time.Time {
	if at.IsZero() {
		return otherwise
	}
	return at
}
