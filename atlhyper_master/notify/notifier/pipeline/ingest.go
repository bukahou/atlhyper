// atlhyper_master_v2/notifier/pipeline/ingest.go
// 入口：把来源提交的告警落成状态，并标出「有什么变化等着通知」
package pipeline

import (
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// apply 把一条提交的告警落到状态上；timing 是策略里反复合并的时长（见 reoccur.go）
func (p *AlertPipeline) apply(incoming alert.Alert, now time.Time, timing reoccurTiming) {
	state := p.alerts[incoming.Fingerprint]
	if incoming.Status == alert.StatusResolved {
		p.applyResolved(state, incoming, now, timing)
		return
	}
	if incoming.AfterCannotTell {
		p.applyStillDown(state, incoming, now)
		return
	}

	incoming.Status, incoming.EndsAt, incoming.UpdatedAt, incoming.Quiet = alert.StatusFiring, nil, now, false
	if incoming.Kind == "" || incoming.Kind == alert.KindResolved || incoming.Kind == alert.KindRepeat {
		incoming.Kind = alert.KindFiring
	}
	switch {
	case state == nil:
		p.openEpisode(incoming, now, timing)
	case state.alert.Status == alert.StatusResolved && !state.resolveHeldUntil.IsZero() && state.reoccurrences > 0:
		p.reopenWhileRecoveryHeld(state, incoming, now, timing)
	case state.alert.Status == alert.StatusResolved:
		p.reopenBeforeResolvedWasSent(state, incoming, now)
	default:
		p.updateFiring(state, incoming, now)
	}
}

// openEpisode 一次新的持续：全新的告警，或结束之后再次触发（结束后不久又触发的算这一轮反复的下一次，见 reoccur.go）
func (p *AlertPipeline) openEpisode(incoming alert.Alert, now time.Time, timing reoccurTiming) {
	if incoming.StartsAt.IsZero() {
		incoming.StartsAt = now
	}
	state := &alertState{alert: incoming, lastAttemptAt: now, wantKind: incoming.Kind, worsenedAt: firstSet(incoming.WorsenedAt, now)}

	// 同一个指纹以前出现过（已结束）：累计通知次数与上次通知时间接着算
	ctx, cancel := p.storeContext()
	previous, err := p.repos.Alerts.Get(ctx, incoming.Fingerprint)
	cancel()
	if err != nil {
		log.Error("读取历史告警失败，通知次数从零算起", "fingerprint", incoming.Fingerprint, "err", err)
	}
	if previous != nil {
		state.notifyCount = previous.NotifyCount
		if previous.LastNotifiedAt != nil {
			state.lastNotifiedAt = *previous.LastNotifiedAt
		}
		if n := quickReoccurrence(previous, now, timing); n > 0 {
			state.reoccurrences, state.reoccurNotifiedAt = n, timeOrZero(previous.ReoccurNotifiedAt)
			nextInRound(alertFromRow(previous), &state.alert, now)
			p.reoccur(state, alertFromRow(previous), now, timing)
		}
	}

	p.alerts[incoming.Fingerprint] = state
	p.persist(state)
}

// reopenBeforeResolvedWasSent 告警结束了、恢复通知还在分组里没发出去，它又触发了。
//
// 收件人眼里它一直在持续：撤掉那条没发出去的恢复，告警接着算作同一次持续，不另发通知 ——
// 否则几十秒内的一出一进会变成「恢复 + 复发」两条。比上一条通知说的重了的照发升级
func (p *AlertPipeline) reopenBeforeResolvedWasSent(state *alertState, incoming alert.Alert, now time.Time) {
	p.dequeue(state)
	state.resolveHeldUntil = time.Time{} // 等着和别的一起说好了的也是
	incoming.StartsAt = state.alert.StartsAt
	carryRound(state.alert, &incoming)
	state.alert = incoming
	state.wantKind = ""
	if incoming.Severity.Rank() > state.lastNotifiedSeverity.Rank() {
		state.worsenedAt = firstSet(incoming.WorsenedAt, now)
		state.alert.Kind, state.wantKind = alert.KindEscalated, alert.KindEscalated
	}
	p.persist(state)
}

// updateFiring 持续中的告警又收到一次提交：更新内容；只有两种情况算「有变化、要通知」——
// 警告级的反复升级成了真正的事件，或严重度升高了
func (p *AlertPipeline) updateFiring(state *alertState, incoming alert.Alert, now time.Time) {
	previous := state.alert
	promoted := incoming.Kind == alert.KindFiring && previous.Kind == alert.KindFlapping
	raised := incoming.Severity.Rank() > previous.Severity.Rank()

	incoming.StartsAt = previous.StartsAt
	carryRound(previous, &incoming)
	if promoted || raised {
		state.rootCovered, state.worsenedAt = false, firstSet(incoming.WorsenedAt, now) // 它自己的新变化：不再算在源头以前的通知里
	}
	switch {
	case promoted:
		state.wantKind = alert.KindFiring
	case raised:
		incoming.Kind = alert.KindEscalated
		incoming.SinceTold(previous, state.announced())
		state.wantKind = alert.KindEscalated
	default:
		incoming.Kind = previous.Kind // 同样的事再报一次：只刷新内容
	}
	state.alert = incoming
	p.persist(state)
}

// applyResolved 告警结束。没有在持续的告警时什么也不做；反复中的恢复通知压着等稳定（见 reoccur.go）
func (p *AlertPipeline) applyResolved(state *alertState, incoming alert.Alert, now time.Time, timing reoccurTiming) {
	if state == nil || state.alert.Status != alert.StatusFiring {
		return
	}
	if incoming.NeverEscalated {
		switch saying := state.alert.SummaryFacts; {
		case state.alert.Kind == alert.KindFlapping:
			return
		case saying != nil && saying.Code == alert.SummaryMemoryKill: // 那一条里已经写了又起来了
			incoming.Quiet = true
			incoming.Say(alert.SummaryFacts{Code: alert.SummaryMemoryQuiet})
		}
	}
	endsAt := now
	if incoming.EndsAt != nil {
		endsAt = *incoming.EndsAt
	}
	state.alert.Status, state.alert.Kind = alert.StatusResolved, alert.KindResolved
	state.alert.EndsAt, state.alert.UpdatedAt = &endsAt, now
	if incoming.Summary != "" {
		state.alert.Summary, state.alert.SummaryFacts = incoming.Summary, incoming.SummaryFacts
	}
	if len(incoming.Details) > 0 {
		merged := make(map[string]string, len(state.alert.Details)+len(incoming.Details))
		for key, value := range state.alert.Details {
			merged[key] = value
		}
		for key, value := range incoming.Details {
			merged[key] = value
		}
		// 是什么问题留着坏的那时的：好起来的那一刻剩下的多半是别的零头（原来是请求失败，那一刻只剩协程数还高一点）
		if was := state.alert.Details[alert.DetailProblemSignal]; was != "" {
			merged[alert.DetailProblemSignal], merged[alert.DetailProblemReason] = was, state.alert.Details[alert.DetailProblemReason]
		}
		state.alert.Details = merged
	}
	state.alert.SayLasted()
	state.wantKind = ""

	// 安静结束（并不是真的恢复），或这次持续从没通知过人：不发恢复通知
	if incoming.Quiet || !state.announced() {
		p.persist(state)
		p.finalize(state)
		return
	}
	if p.holdRecovery(state, now, timing) {
		p.dequeue(state) // 还在分组里没发出去的「反复出现」等不发了：它已经结束
		p.persist(state)
		return
	}
	if p.coGroupOf(state) == "" && p.holdForParty(state, now) {
		p.dequeue(state)
		p.persist(state)
		return
	}
	p.persist(state)
	state.wantKind = alert.KindResolved
}

// finalize 一条已结束的告警不再需要任何通知：撤掉它在分组里待发的内容，记下结束的时刻（判断之后是不是很快又触发），
// 从内存里移除（库里的行保留）
func (p *AlertPipeline) finalize(state *alertState) {
	p.dequeue(state)
	if state.alert.Status == alert.StatusResolved {
		state.settledAt, state.resolveHeldUntil = p.now(), time.Time{}
		p.persist(state)
	}
	delete(p.alerts, state.alert.Fingerprint)
}
