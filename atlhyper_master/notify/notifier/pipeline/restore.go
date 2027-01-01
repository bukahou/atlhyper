// atlhyper_master_v2/notifier/pipeline/restore.go
// 重启恢复与定期清理
package pipeline

import (
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// restoreFromStore Master 重启后从库里恢复：
//
//   - 持续中的告警：通知过的不重复发「触发」，重复提醒从上次通知的时刻接着算；
//     从没进入过发送的（重启前还在分组里等待）重新走一次路由
//   - 还没有定论的批次（待发 / 等重试）：接着发，已尝试的次数接着算
//   - 停了很久的，说「正在发生」的先等引擎看过（见 long_gap.go）
func (p *AlertPipeline) restoreFromStore() {
	now := p.now()
	ctx, cancel := p.storeContext()
	defer cancel()

	rows, err := p.repos.Alerts.ListFiring(ctx)
	if err != nil {
		log.Error("恢复持续中的告警失败", "err", err)
	}
	for _, row := range rows {
		state := stateFromRow(row)
		state.settlesAt = now.Add(settleAfterStart)
		switch {
		case !state.lastNotifiedAt.IsZero():
			state.lastAttemptAt = state.lastNotifiedAt
		case !overdue(state.alert.UpdatedAt, now):
			state.lastAttemptAt, state.wantKind = now, state.alert.Kind
		}
		p.alerts[row.Fingerprint] = state
	}
	// 反复中的恢复通知还压着的：接着等，到点照常发（见 reoccur.go）
	held, err := p.repos.Alerts.ListHeldResolved(ctx)
	if err != nil {
		log.Error("恢复压着的恢复通知失败", "err", err)
	}
	for _, row := range held {
		state := stateFromRow(row)
		state.lastAttemptAt = now
		p.alerts[row.Fingerprint] = state
	}

	deliveries, err := p.repos.Deliveries.ListUnfinished(ctx)
	if err != nil {
		log.Error("恢复未完成的批次失败", "err", err)
	}
	for _, delivery := range deliveries {
		batch := p.batches[delivery.BatchID]
		if batch == nil {
			p.batchSeq++
			batch = &batchState{id: delivery.BatchID, seq: p.batchSeq, receiverID: delivery.ReceiverID,
				attempts: delivery.Attempts, nextAttemptAt: now, restored: true}
			if delivery.NextAttemptAt != nil {
				batch.nextAttemptAt = *delivery.NextAttemptAt
			}
			p.batches[delivery.BatchID] = batch
		}
		item := batchItem{fingerprint: delivery.Fingerprint, kind: alert.Kind(delivery.Kind)}
		if id, isNotice := alert.NoticeIDOf(delivery.Fingerprint); isNotice {
			item.noticeID = id
		} else if state := p.alerts[delivery.Fingerprint]; state != nil {
			item.severity = state.lastNotifiedSeverity
		}
		batch.items = append(batch.items, item)
	}

	p.restorePlansWaiting()
	p.deferOverdueBatches(now)
	if len(p.alerts) > 0 || len(p.batches) > 0 {
		log.Info("已从库里恢复通知状态", "firingAlerts", len(p.alerts), "unfinishedBatches", len(p.batches))
	}
}

// cleanupIfDue 每小时清理一次：超过 30 天的送达记录与说明、结束超过 30 天的告警、过期超过 30 天的静默
func (p *AlertPipeline) cleanupIfDue(now time.Time) {
	if !p.lastCleanupAt.IsZero() && now.Sub(p.lastCleanupAt) < cleanupInterval {
		return
	}
	p.lastCleanupAt = now
	before := now.Add(-retentionPeriod)
	ctx, cancel := p.storeContext()
	defer cancel()

	deliveries, err := p.repos.Deliveries.DeleteBefore(ctx, before)
	if err != nil {
		log.Error("清理送达记录失败", "err", err)
	}
	alerts, err := p.repos.Alerts.DeleteResolvedBefore(ctx, before)
	if err != nil {
		log.Error("清理已结束的告警失败", "err", err)
	}
	silences, err := p.repos.Silences.DeleteEndedBefore(ctx, before)
	if err != nil {
		log.Error("清理过期的静默失败", "err", err)
	}
	notices, err := p.repos.Notices.DeleteBefore(ctx, before)
	if err != nil {
		log.Error("清理过期的说明失败", "err", err)
	}
	if deliveries+alerts+silences+notices > 0 {
		log.Info("已清理过期的通知数据", "deliveries", deliveries, "alerts", alerts, "silences", silences, "notices", notices)
	}
}
