package pipeline

import (
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 停了很久才起来（或还原了旧备份）之后：库里还写着在持续的告警，要等引擎按新快照看过才知道还在不在。
// 看过之前不发「触发」「重复提醒」，免得把早就过去的说成正在发生；看过之后还在持续的照发、已经不在的不发。
// 说明与恢复通知说的是已经过去的事，隔多久都是对的，照旧接着发

const (
	// longOverdue 原定该发的时刻过去多久算停了很久。短时间重启照旧马上接着发
	longOverdue = time.Hour
	// settleAfterStart 起来之后等多久：引擎判恢复最长要连续 10 分钟，再留出 Agent 连上、推第一份快照的时间
	settleAfterStart = 15 * time.Minute
)

// overdue 原定 due 该发、到现在已经过去很久
func overdue(due, now time.Time) bool { return now.Sub(due) > longOverdue }

// saysOngoing 这种变化说的是「正在发生」（说明、恢复通知不是）
func (i batchItem) saysOngoing() bool {
	return i.noticeID == "" && i.kind != alert.KindResolved
}

// deferOverdueBatches 停机前没送达、已经过去很久的批次：说「正在发生」的先等引擎看过
func (p *AlertPipeline) deferOverdueBatches(now time.Time) {
	settled := now.Add(settleAfterStart)
	for _, batch := range p.batches {
		if !overdue(batch.nextAttemptAt, now) {
			continue
		}
		for _, item := range batch.items {
			if !item.saysOngoing() {
				continue
			}
			batch.nextAttemptAt, batch.overdue = settled, true
			if state := p.alerts[item.fingerprint]; state != nil {
				state.lastAttemptAt = settled // 到时候发的就是这一条，重复提醒从那时起算
			}
		}
	}
}

// outdated 等过之后，这一项说的「正在发生」已经不在了
func (p *AlertPipeline) outdated(batch *batchState, item batchItem) bool {
	if !batch.overdue || !item.saysOngoing() {
		return false
	}
	state := p.alerts[item.fingerprint]
	return state == nil || state.alert.Status != alert.StatusFiring
}
