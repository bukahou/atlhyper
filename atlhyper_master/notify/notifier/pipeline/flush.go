// atlhyper_master_v2/notifier/pipeline/flush.go
// 分组发出：到期的分组按接收人拆成批次，每条告警写一条送达记录
package pipeline

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/routing"
	"AtlHyper/atlhyper_master/store/database"
)

// flushDueGroups 发出所有到期的分组
func (p *AlertPipeline) flushDueGroups(current *settings, now time.Time) {
	for _, key := range p.sortedGroupKeys() {
		group := p.groups[key]
		if len(group.pending) == 0 || now.Before(group.flushAt()) {
			continue
		}
		p.flushGroup(key, group, current, now)
	}
}

// flushGroup 把一个分组里待发的内容发出去：一个接收人一个批次。
// 没有任何可用接收人时，每条告警记一条 no-receiver —— 不算通知过，之后由重复提醒补发
func (p *AlertPipeline) flushGroup(key groupKey, group *groupState, current *settings, now time.Time) {
	var items []batchItem
	for _, fingerprint := range group.order {
		kind, waiting := group.pending[fingerprint]
		if waiting && p.alerts[fingerprint] != nil {
			items = append(items, batchItem{fingerprint: fingerprint, kind: kind, severity: p.alerts[fingerprint].alert.Severity})
		}
	}
	group.pending, group.order, group.lastFlushAt = make(map[string]alert.Kind), nil, now
	if len(items) == 0 {
		return
	}
	for _, item := range items {
		if item.kind == alert.KindResolved {
			p.noteImpactOutcome(p.alerts[item.fingerprint])
		} else {
			p.noteLinkedRoot(p.alerts[item.fingerprint])
		}
	}

	receivers := routing.ReceiversForRule(current.policy, current.rules, current.receivers, key.ruleID)
	if len(receivers) == 0 {
		own := p.withoutRepresented(items)
		p.recordDeliveries(newBatchID(), nil, own, database.NotifyDeliveryNoReceiver, now)
		if len(own) > 0 {
			p.warnNoReceiver(key.clusterID, len(own))
		}
	}
	for _, receiver := range receivers {
		batchID := newBatchID()
		p.recordDeliveries(batchID, receiver, items, database.NotifyDeliveryPending, now)
		p.batchSeq++
		p.batches[batchID] = &batchState{id: batchID, seq: p.batchSeq, receiverID: receiver.ID, items: slices.Clone(items), nextAttemptAt: now}
	}

	delivered := len(receivers) > 0
	for _, item := range items {
		state := p.alerts[item.fingerprint]
		state.queued = nil
		state.lastAttemptAt, state.lastNotifiedAt = now, now
		if delivered {
			state.notifyCount++
			if item.kind != alert.KindRepeat {
				state.lastNotifiedKind, state.lastNotifiedSeverity = item.kind, state.alert.Severity
				state.toldFacts = state.alert.SummaryFacts
				state.firstToldAt, state.changeToldAt = firstSet(state.firstToldAt, now), now
			}
			if item.kind == alert.KindReoccurring {
				state.reoccurNotifiedAt = now
			}
		}
		if state.alert.Status == alert.StatusResolved {
			state.settledAt = now // 恢复通知交给批次：之后很快又触发的算反复
		}
		p.persist(state)
		if state.alert.Status == alert.StatusResolved {
			delete(p.alerts, item.fingerprint) // 恢复通知已交给批次，这条告警没有别的事了
		}
	}
}

// withoutRepresented 没有接收人时，哪几条要各记一条：源头（或它那一组合成的那条）已经轮到说、或正在这一批里的，跟着坏的由它代表，不另记。
// 只影响记不记，不影响之后说不说：都还不算告诉过人，配上接收人之后照原来的规矩补说
func (p *AlertPipeline) withoutRepresented(items []batchItem) []batchItem {
	inBatch := make(map[string]bool, len(items))
	for _, item := range items {
		inBatch[item.fingerprint] = true
	}
	return slices.DeleteFunc(slices.Clone(items), func(item batchItem) bool {
		state := p.alerts[item.fingerprint]
		link := p.inhibitors[item.fingerprint]
		return slices.ContainsFunc([]string{link.root, link.near, p.coGroupOf(state)}, func(teller string) bool {
			other := p.alerts[teller]
			return other != nil && other != state && other.alert.Status == alert.StatusFiring && (inBatch[teller] || other.unheard())
		})
	})
}

// recordDeliveries 为一个批次写送达记录：每条告警一条。receiver 为 nil 表示没有接收人
func (p *AlertPipeline) recordDeliveries(batchID string, receiver *database.NotifyReceiver, items []batchItem, status string, now time.Time) {
	ctx, cancel := p.storeContext()
	defer cancel()
	for _, item := range items {
		state := p.alerts[item.fingerprint]
		a := state.alert
		titleCode, titleParams := alert.TitlePhraseOf(a)
		delivery := &database.NotifyDelivery{
			BatchID: batchID, Fingerprint: item.fingerprint, AlertTitle: a.Title, TitleCode: titleCode, TitleParams: titleParams, What: a.What().JSON(),
			IncidentID: a.Detail(alert.DetailIncidentID),
			Kind:       string(item.kind), Status: status, CreatedAt: now, UpdatedAt: now,
		}
		if item.kind == alert.KindReoccurring {
			delivery.Reoccurrences = state.reoccurrences + 1 // 与消息里写的是同一个数
		}
		if receiver != nil {
			delivery.ReceiverID, delivery.ReceiverName, delivery.ReceiverType = receiver.ID, receiver.Name, receiver.Type
		}
		if err := p.repos.Deliveries.Create(ctx, delivery); err != nil {
			log.Error("送达记录落库失败", "fingerprint", item.fingerprint, "err", err)
		}
	}
}

// warnNoReceiver 记录「没有任何可用的接收人」。
//
// 没配接收人是一个持续的状态，而告警不断产生：同一个集群在一个时间窗内只记一次，
// droppedSinceLastLog 是上一条日志之后同集群未发送、也未记录的次数。每条告警本身都有 no-receiver 的送达记录可查
func (p *AlertPipeline) warnNoReceiver(clusterID string, alerts int) {
	allowed, dropped := p.noReceiverWarnings.allow(clusterID)
	if !allowed {
		return
	}
	log.Warn("没有任何可用的接收人，告警未发送",
		"cluster", clusterID, "alerts", alerts,
		"droppedSinceLastLog", dropped, "logInterval", noReceiverWarnWindow.String())
}
