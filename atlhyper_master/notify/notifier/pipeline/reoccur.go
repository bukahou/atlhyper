// atlhyper_master_v2/notifier/pipeline/reoccur.go
// 反复的合并：同一个告警恢复通知发出后短时间内又触发，不再一来一回成对地发。
//
//   - 第一次恢复、第一次又触发（这一轮反复的第 1 次）：照旧各发一条
//   - 之后（第 1 次起又结束的）：恢复通知压着，稳定满「反复中的恢复要稳定多久」才发；
//     压着期间又触发的不另发「触发」，改发「反复出现」（这一轮多久里第几次坏、每次大约多久），至多每「反复出现的间隔」一条
//   - 真的变化（严重度比上次高、成员变多）照发，不受间隔限制
//
// 没发出去的都记日志；次数、时刻、压着的恢复都落库，重启后接着算。三个时长在通知策略里
package pipeline

import (
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
)

// reoccurTiming 策略里反复合并的三个时长；window 为 0 = 不合并
type reoccurTiming struct {
	window, settle, interval time.Duration
}

// reoccurTimingOf 读不到策略时按出厂值
func reoccurTimingOf(current *settings) reoccurTiming {
	policy := database.DefaultNotifyPolicy()
	if current != nil && current.policy != nil {
		policy = current.policy
	}
	return reoccurTiming{
		window:   time.Duration(policy.ReoccurWindowSeconds) * time.Second,
		settle:   time.Duration(policy.ReoccurSettleSeconds) * time.Second,
		interval: time.Duration(policy.ReoccurNoticeIntervalSeconds) * time.Second,
	}
}

// quickReoccurrence 上一次已结束、不再有通知（恢复交出去或压着到点）之后 window 内又触发：返回这一轮的第几次；不算反复为 0
func quickReoccurrence(previous *database.NotifyAlert, now time.Time, timing reoccurTiming) int {
	if timing.window <= 0 || previous == nil || previous.Status != string(alert.StatusResolved) || previous.SettledAt == nil {
		return 0
	}
	if now.Sub(*previous.SettledAt) >= timing.window {
		return 0
	}
	return previous.Reoccurrences + 1
}

// reoccur 这一轮反复里又触发了一次（state.reoccurrences 已加过）：第 2 次起决定发不发「反复出现」。
// before 是又触发之前收件人最后知道的样子（严重度、成员数），用来判断是不是真的变化
func (p *AlertPipeline) reoccur(state *alertState, before alert.Alert, now time.Time, timing reoccurTiming) {
	if state.reoccurrences < 2 {
		state.wantKind = state.alert.Kind
		return
	}
	n := state.reoccurrences + 1 // 第一次坏的也算
	if state.alert.Details == nil {
		state.alert.Details = map[string]string{}
	}
	state.alert.Details[alert.DetailReoccurrences] = strconv.Itoa(n)
	inner := state.alert.SummaryFacts
	if inner == nil { // 没有结构化内容的（K8s 事件、加这一项之前落库的）：里面那一句照原文
		inner = &alert.SummaryFacts{Code: alert.SummaryRaw, Raw: state.alert.Summary}
	}
	state.alert.Say(alert.SummaryFacts{Code: alert.SummaryReoccurring, Count: n, Inner: inner, Round: roundOf(state.alert).facts(state.reoccurrences, now)})
	if state.alert.Severity.Rank() > before.Severity.Rank() {
		state.worsenedAt = firstSet(state.alert.WorsenedAt, now)
		state.alert.Kind, state.wantKind, state.force = alert.KindEscalated, alert.KindEscalated, true
		return
	}
	state.alert.Kind = alert.KindReoccurring
	grew := memberCount(state.alert) > memberCount(before)
	if !grew && !state.reoccurNotifiedAt.IsZero() && now.Sub(state.reoccurNotifiedAt) < timing.interval {
		log.Info("反复出现：距上一条不到间隔，合并不发", "fingerprint", state.alert.Fingerprint, "reoccurrences", n,
			"lastNoticeAt", state.reoccurNotifiedAt, "nextAllowedAt", state.reoccurNotifiedAt.Add(timing.interval))
		return
	}
	state.wantKind, state.force = alert.KindReoccurring, true
}

// memberCount 告警详情里的成员数；没有或读不出为 0
func memberCount(a alert.Alert) int {
	n, err := strconv.Atoi(a.Details[alert.DetailMemberCount])
	if err != nil {
		return 0
	}
	return n
}

// holdRecovery 这一轮反复里又结束了：恢复通知压着，稳定满 settle 再发（见 releaseHeldRecoveries）
func (p *AlertPipeline) holdRecovery(state *alertState, now time.Time, timing reoccurTiming) bool {
	if state.reoccurrences < 1 || timing.window <= 0 || timing.settle <= 0 {
		return false
	}
	state.resolveHeldUntil = now.Add(timing.settle)
	log.Info("反复中的告警又结束了，恢复通知等稳定后再发", "fingerprint", state.alert.Fingerprint,
		"reoccurrences", state.reoccurrences, "heldUntil", state.resolveHeldUntil)
	return true
}

// reopenWhileRecoveryHeld 恢复通知压着时又触发：收件人没收到恢复，接着算同一次持续，这一轮反复的次数加一
func (p *AlertPipeline) reopenWhileRecoveryHeld(state *alertState, incoming alert.Alert, now time.Time, timing reoccurTiming) {
	before := state.alert
	nextInRound(before, &incoming, now)
	incoming.StartsAt = before.StartsAt
	state.alert = incoming
	state.resolveHeldUntil = time.Time{}
	state.reoccurrences++
	p.reoccur(state, before, now, timing)
	p.persist(state)
}

// releaseHeldRecoveries 压着的恢复通知到点：通知过的发恢复，否则不用发（收件人最后知道的就是恢复）
func (p *AlertPipeline) releaseHeldRecoveries(now time.Time) {
	for _, fingerprint := range p.sortedFingerprints() {
		state := p.alerts[fingerprint]
		if state == nil || state.alert.Status != alert.StatusResolved || state.resolveHeldUntil.IsZero() || p.waitsForParty(state, now) {
			continue
		}
		if !state.announced() {
			p.finalize(state)
			continue
		}
		p.releaseTogether(state, now)
	}
}
