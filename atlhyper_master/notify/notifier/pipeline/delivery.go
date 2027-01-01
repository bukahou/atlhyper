// atlhyper_master_v2/notifier/pipeline/delivery.go
// 发送与重试：到点的批次渲染后在后台发出，不等它发完；结果回到管道的协程里再写送达记录。
// 一个渠道慢（单次最长 sendTimeout）时别的接收人照常收；同一个接收人一次只发一条、按先后发；同时在发的有上限
package pipeline

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/notify/notifier/template"
	"AtlHyper/atlhyper_master/store/database"
)

// sendJob 一次待执行的发送
type sendJob struct {
	batch    *batchState
	receiver *database.NotifyReceiver
	message  *channel.Message
}

// sendResult 一次发送有了结果
type sendResult struct {
	job sendJob
	err error
}

// sendDueBatches 开始发到点的批次（首次发送与重试走同一条路），发到上限为止；接收人正在收上一条的先等着，
// 那一条有了结果会再来一遍（见 afterSend）。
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

	for _, batch := range due {
		if p.sending[batch.receiverID] {
			continue // 正在给它发：这一条在发，或排在它前面的还没发完
		}
		receiver := current.receiver(batch.receiverID)
		switch {
		case receiver == nil:
			p.closeBatch(batch, database.NotifyDeliveryAbandoned, "接收人已删除", errorReceiverDeleted, now)
			continue
		case !receiver.Enabled:
			p.closeBatch(batch, database.NotifyDeliveryAbandoned, "接收人已停用", errorReceiverDisabled, now)
			continue
		}
		if len(p.sending) >= p.sendConcurrency {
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
		p.startSend(sendJob{batch: batch, receiver: receiver, message: message})
	}
}

// startSend 在后台发一条；结果送回管道的协程（状态仍只由它修改）
func (p *AlertPipeline) startSend(job sendJob) {
	p.sending[job.receiver.ID] = true
	go func() {
		ctx, cancel := context.WithTimeout(p.sendCtx, sendTimeout)
		defer cancel()
		p.results <- sendResult{job: job, err: p.sender.Send(ctx, job.receiver, job.message)} // 容量等于上限，不会卡住
	}()
}

// finishSend 记下结果，这个接收人可以收下一条了
func (p *AlertPipeline) finishSend(r sendResult) {
	delete(p.sending, r.job.receiver.ID)
	p.recordSendResult(r.job, r.err, p.now())
}

// afterSend 一次发送有了结果：记下，接着发在等的
func (p *AlertPipeline) afterSend(r sendResult) {
	p.finishSend(r)
	if len(p.batches) == 0 {
		return
	}
	current, err := p.loadSettings()
	if err != nil {
		log.Error("读取通知配置失败，在等的稍后再发", "err", err)
		return
	}
	p.sendDueBatches(current, p.now())
}

// drainSends 停机收尾：不再开始新的；正在发的最多再等 stopGrace，到了就打断，按失败记（留着重启后接着发）
func (p *AlertPipeline) drainSends() {
	defer p.cancelSends()
	grace := time.NewTimer(p.stopGrace)
	defer grace.Stop()
	for len(p.sending) > 0 {
		select {
		case r := <-p.results:
			p.finishSend(r)
		case <-grace.C:
			log.Warn("停机时还有通知没发完，打断，重启后接着发", "sending", len(p.sending))
			p.cancelSends()
			grace.Reset(sendAbortGrace)
			for len(p.sending) > 0 {
				select {
				case r := <-p.results:
					p.finishSend(r)
				case <-grace.C:
					return // 打断了也不返回的不等了；送达记录里它还是没发出，重启后接着发
				}
			}
		}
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
		return nil, "render: " + err.Error()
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
	errorOutdated         = "outdated"           // 停了很久才起来，要说的「正在发生」已经过去（见 long_gap.go）
	errorPlanSettled      = "plan_settled"       // 方案已经不在等人批准，或事件已经好了（见 plan_waiting.go）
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
