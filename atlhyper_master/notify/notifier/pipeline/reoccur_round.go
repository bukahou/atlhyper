package pipeline

import (
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// reoccurRound 这一轮反复：第一次从什么时候坏、眼下这一次从什么时候坏、已经结束的几次一共坏了多久。记在告警的详情里，随告警落库
type reoccurRound struct {
	since, spell time.Time
	broken       time.Duration
}

// roundOf 读回；没有记过的（第一次坏）从它自己算起
func roundOf(a alert.Alert) reoccurRound {
	r := reoccurRound{since: a.StartsAt, spell: a.StartsAt}
	since, err1 := time.Parse(time.RFC3339, a.Detail(alert.DetailRoundSince))
	spell, err2 := time.Parse(time.RFC3339, a.Detail(alert.DetailRoundSpell))
	broken, err3 := strconv.ParseInt(a.Detail(alert.DetailRoundBroken), 10, 64)
	if err1 == nil && err2 == nil && err3 == nil {
		r = reoccurRound{since, spell, time.Duration(broken) * time.Second}
	}
	return r
}

// nextInRound 上一次（before，已结束）之后又坏了：上一次坏的多久加进去，眼下这一次从新的开始算
func nextInRound(before alert.Alert, incoming *alert.Alert, now time.Time) {
	r := roundOf(before)
	next := now
	if before.EndsAt != nil {
		r.broken += max(0, before.EndsAt.Sub(r.spell))
		if incoming.StartsAt.After(*before.EndsAt) {
			next = incoming.StartsAt
		}
	}
	r.spell = next
	r.keepIn(incoming)
}

func (r reoccurRound) keepIn(a *alert.Alert) {
	a.Details = withDetail(a.Details, alert.DetailRoundSince, r.since.UTC().Format(time.RFC3339))
	a.Details = withDetail(a.Details, alert.DetailRoundSpell, r.spell.UTC().Format(time.RFC3339))
	a.Details = withDetail(a.Details, alert.DetailRoundBroken, strconv.FormatInt(int64(r.broken/time.Second), 10))
}

// facts 写进那一句的：到 now 为止多久、前 ended 次平均坏多久
func (r reoccurRound) facts(ended int, now time.Time) *alert.RoundFacts {
	if ended <= 0 || r.broken <= 0 || !now.After(r.since) {
		return nil
	}
	return &alert.RoundFacts{Seconds: int64(now.Sub(r.since) / time.Second), EachSeconds: int64(r.broken/time.Second) / int64(ended)}
}

// carryRound 同一次持续里内容更新了：这一轮记着的接着留
func carryRound(before alert.Alert, incoming *alert.Alert) {
	if before.Detail(alert.DetailRoundSince) != "" {
		roundOf(before).keepIn(incoming)
	}
}
