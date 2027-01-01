package pipeline

import (
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// applyStillDown 数据回来、确认还坏着。只有现在说的是「读不到数据，不知道好没好」的才改成它、再说一次：
// 改过之后说的就不是那一句了，再确认多少次都不会多说，重启后也一样（说的是什么随告警落库）
func (p *AlertPipeline) applyStillDown(state *alertState, incoming alert.Alert, now time.Time) {
	if state == nil || state.alert.Status != alert.StatusFiring || !state.alert.SummaryFacts.CouldNotTell() {
		return
	}
	previous := state.alert
	incoming.AfterCannotTell, incoming.UpdatedAt = false, now
	incoming.StartsAt, incoming.Kind = previous.StartsAt, previous.Kind
	incoming.SayStillDown(previous, now)
	if incoming.Severity.Rank() > previous.Severity.Rank() {
		state.worsenedAt = firstSet(incoming.WorsenedAt, now)
		if state.announced() {
			incoming.Kind = alert.KindEscalated
		}
	}
	state.alert = incoming
	if state.queued == nil { // 还在分组里没发出去的：就发这一条的内容
		state.wantKind, state.force = incoming.Kind, true
	}
	p.persist(state)
}
