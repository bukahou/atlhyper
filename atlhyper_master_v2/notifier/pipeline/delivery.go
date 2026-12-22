// atlhyper_master_v2/notifier/pipeline/delivery.go
// 发送与重试：到点的批次渲染后并行发出，结果写回送达记录
package pipeline

import (
	"context"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
	"AtlHyper/atlhyper_master_v2/notifier/template"
)

// sendJob 一次待执行的发送
type sendJob struct {
	batch    *batchState
	receiver *database.NotifyReceiver
	message  *channel.Message
}

// sendDueBatches 发送所有到点的批次（首次发送与重试走同一条路）。
//
// 每次都按告警当前的内容重新渲染：重试发出去的是最新状态，而不是失败那一刻的快照
func (p *AlertPipeline) sendDueBatches(current *settings, now time.Time) {
	var due []*batchState
	for _, batch := range p.batches {
		if !batch.nextAttemptAt.After(now) {
			due = append(due, batch)
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].seq < due[j].seq })

	var jobs []sendJob
	for _, batch := range due {
		receiver := current.receiver(batch.receiverID)
		switch {
		case receiver == nil:
			p.closeBatch(batch, database.NotifyDeliveryAbandoned, "接收人已删除", errorReceiverDeleted, now)
			continue
		case !receiver.Enabled:
			p.closeBatch(batch, database.NotifyDeliveryAbandoned, "接收人已停用", errorReceiverDisabled, now)
			continue
		}
		if (batch.attempts > 0 || batch.restored) && !p.recheckBatch(batch, current, now) {
			continue
		}
		message, reason := p.renderBatch(batch, receiver.Type, now)
		if message == nil {
			p.closeBatch(batch, database.NotifyDeliveryAbandoned, reason, errorRenderFailed, now)
			continue
		}
		jobs = append(jobs, sendJob{batch: batch, receiver: receiver, message: message})
	}

	for index, err := range p.runSendJobs(jobs) {
		p.recordSendResult(jobs[index], err, now)
	}
}

// renderBatch 批次的消息；渲染不出来时返回放弃的原因
func (p *AlertPipeline) renderBatch(batch *batchState, receiverType string, now time.Time) (*channel.Message, string) {
	if id := batch.noticeID(); id != "" {
		return p.renderNotice(id, receiverType, now)
	}
	items := p.renderItems(batch)
	if len(items) == 0 {
		return nil, "要发的内容已不存在（问题已结束并清理）"
	}
	message, err := p.renderer.Render(receiverType, items, now)
	if err != nil {
		return nil, "消息渲染失败: " + err.Error()
	}
	return message, ""
}

// renderItems 批次里各告警的当前内容。持续中的在内存里；已结束的从库里取
func (p *AlertPipeline) renderItems(batch *batchState) []template.Item {
	ctx, cancel := p.storeContext()
	defer cancel()

	items := make([]template.Item, 0, len(batch.items))
	for _, item := range batch.items {
		if state := p.alerts[item.fingerprint]; state != nil {
			items = append(items, template.Item{Alert: state.alert, Kind: item.kind, Impacted: p.impactedSubjects(item.fingerprint),
				Affected: p.affectedOf(item.fingerprint)})
			continue
		}
		row, err := p.repos.Alerts.Get(ctx, item.fingerprint)
		if err != nil {
			log.Error("读取告警失败，本条不计入消息", "fingerprint", item.fingerprint, "err", err)
			continue
		}
		if row != nil {
			items = append(items, template.Item{Alert: alertFromRow(row), Kind: item.kind})
		}
	}
	return items
}

// runSendJobs 并行执行发送（并发数有上限），返回与 jobs 一一对应的结果。
// 并行是为了让一个慢的接收人不拖住别的；等全部结束再返回，状态仍只由本协程修改
func (p *AlertPipeline) runSendJobs(jobs []sendJob) []error {
	results := make([]error, len(jobs))
	slots := make(chan struct{}, p.sendConcurrency)
	var wg sync.WaitGroup
	for index, job := range jobs {
		wg.Add(1)
		slots <- struct{}{}
		go func(index int, job sendJob) {
			defer wg.Done()
			defer func() { <-slots }()
			ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
			defer cancel()
			results[index] = p.sender.Send(ctx, job.receiver, job.message)
		}(index, job)
	}
	wg.Wait()
	return results
}

// 没发出去就放弃的类别（与 channel.SendError* 一起构成送达记录的 error_kind）
const (
	errorReceiverDeleted  = "receiver_deleted"
	errorReceiverDisabled = "receiver_disabled"
	errorRenderFailed     = "render_failed" // 告警或说明已不在、消息渲染失败
	// 重试之前按现在的配置重看，这个接收人不该再收到（见 recheck.go）
	errorNotRouted        = "not_routed"         // 规则改了，不再发给它
	errorBelowMinSeverity = "below_min_severity" // 不到默认策略现在的严重度门槛
	errorSilenced         = "silenced"           // 被静默了
	errorSourceDisabled   = "source_disabled"    // 这一类告警的通知关掉了
	errorResolvedDisabled = "resolved_disabled"  // 恢复消息关掉了
)

// recordSendResult 记下一次发送的结果：成功即结束；失败则安排重试，重试用尽后放弃。
// 每次都把这一次发出去的消息写进送达记录（重试时按最新内容重新渲染，存的是最后一次发的）
func (p *AlertPipeline) recordSendResult(job sendJob, sendErr error, now time.Time) {
	batch := job.batch
	batch.attempts++
	message := &database.NotifyDeliveryMessage{Subject: job.message.Subject, Body: job.message.Body, Format: job.message.Format}
	if sendErr == nil {
		p.closeBatchWith(batch, database.NotifyDeliveryResult{Status: database.NotifyDeliverySuccess, Attempts: batch.attempts, UpdatedAt: now, Message: message})
		return
	}

	// 发送器按约定不会把凭据放进错误里；这里再抹一遍，送达记录与日志是最后一道
	reason := truncate(channel.ScrubSecrets(sendErr.Error(), channel.ReceiverSecrets(job.receiver)...), maxLastErrorLength)
	kind := channel.ErrorKindOf(sendErr)
	if batch.attempts > len(retryBackoff) {
		log.Warn("通知发送失败，重试已用尽，放弃", "receiver", job.receiver.Name, "attempts", batch.attempts, "kind", kind, "err", reason)
		p.closeBatchWith(batch, database.NotifyDeliveryResult{Status: database.NotifyDeliveryAbandoned, Attempts: batch.attempts, LastError: reason, ErrorKind: kind, UpdatedAt: now, Message: message})
		return
	}

	batch.nextAttemptAt = now.Add(retryBackoff[batch.attempts-1])
	log.Warn("通知发送失败，稍后重试", "receiver", job.receiver.Name, "attempts", batch.attempts,
		"retryIn", retryBackoff[batch.attempts-1].String(), "err", reason)
	nextAttemptAt := batch.nextAttemptAt
	p.updateBatch(batch, database.NotifyDeliveryResult{
		Status: database.NotifyDeliveryFailed, Attempts: batch.attempts, LastError: reason, ErrorKind: kind,
		NextAttemptAt: &nextAttemptAt, UpdatedAt: now, Message: message,
	})
}

// closeBatch 批次有了定论（成功 / 放弃）：写回送达记录并从内存里移除
func (p *AlertPipeline) closeBatch(batch *batchState, status, reason, kind string, now time.Time) {
	p.closeBatchWith(batch, database.NotifyDeliveryResult{Status: status, Attempts: batch.attempts, LastError: reason, ErrorKind: kind, UpdatedAt: now})
}

// closeBatchWith 同 closeBatch，结果里可带这一次发出去的消息（存进送达记录）
func (p *AlertPipeline) closeBatchWith(batch *batchState, result database.NotifyDeliveryResult) {
	p.updateBatch(batch, result)
	delete(p.batches, batch.id)
}

// updateBatch 把结果写到批次现在还有的几项上（重试前停下的几项已各自写了原因，不再动）
func (p *AlertPipeline) updateBatch(batch *batchState, result database.NotifyDeliveryResult) {
	fingerprints := make([]string, len(batch.items))
	for i, item := range batch.items {
		fingerprints[i] = item.fingerprint
	}
	p.updateDeliveries(batch.id, fingerprints, result)
}

func (p *AlertPipeline) updateDeliveries(batchID string, fingerprints []string, result database.NotifyDeliveryResult) {
	ctx, cancel := p.storeContext()
	defer cancel()
	if err := p.repos.Deliveries.UpdateBatch(ctx, batchID, fingerprints, result); err != nil {
		log.Error("送达记录更新失败", "batch", batchID, "err", err)
	}
}

// truncate 按字符数截断
func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
