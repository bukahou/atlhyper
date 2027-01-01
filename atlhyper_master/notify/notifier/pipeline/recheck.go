// atlhyper_master_v2/notifier/pipeline/recheck.go
// 重试与重启后接着发之前：按现在的配置重看批次里的每一项，这个接收人还该不该收。
// 不该收的停下（送达记录写原因），不转发给新的接收人；配置读不到时整轮跳过（见 tick），不当成不该收
package pipeline

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/silence"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// stopReasonText 重试前停下的原因（送达记录里的原文；页面按 error_kind 取中日文）
var stopReasonText = map[string]string{
	errorNotRouted:        "通知规则改了，不再发给这个接收人",
	errorBelowMinSeverity: "不到现在的严重度门槛",
	errorSilenced:         "已被静默",
	errorSourceDisabled:   "这一类告警的通知已关掉",
	errorResolvedDisabled: "恢复消息已关掉",
	errorOutdated:         "主控停了很久才起来，这件事已经过去了",
	errorPlanSettled:      "方案已经不在等人批准，或事件已经好了",
}

// recheckBatch 去掉批次里这个接收人不该再收到的几项，返回还有没有要发的
func (p *AlertPipeline) recheckBatch(batch *batchState, current *settings, now time.Time) bool {
	kept := make([]batchItem, 0, len(batch.items))
	stopped := map[string][]string{} // 原因 → 指纹
	for _, item := range batch.items {
		reason := p.whyStop(item, batch.receiverID, current, now)
		if reason == "" && p.outdated(batch, item) {
			reason = errorOutdated
		}
		if reason != "" {
			stopped[reason] = append(stopped[reason], item.fingerprint)
			continue
		}
		kept = append(kept, item)
	}
	for reason, fingerprints := range stopped {
		p.updateDeliveries(batch.id, fingerprints, database.NotifyDeliveryResult{
			Status: database.NotifyDeliveryAbandoned, Attempts: batch.attempts, LastError: stopReasonText[reason], ErrorKind: reason, UpdatedAt: now})
	}
	batch.items = kept
	if len(kept) == 0 {
		delete(p.batches, batch.id)
		return false
	}
	return true
}

// whyStop 按现在的来源开关、规则、门槛与静默，这一项还该不该发给这个接收人；该发为空串，不该发给原因。
// 告警或说明读不到时不下结论（空串），由渲染那一步处理
func (p *AlertPipeline) whyStop(item batchItem, receiverID int64, current *settings, now time.Time) string {
	a := p.routedAlert(item)
	if a == nil {
		return ""
	}
	if item.kind == alert.Kind(aiops.ActivityPlanWaiting) {
		if !p.plansWaiting.enabled() {
			return errorSourceDisabled
		}
		if !p.plansStillWaiting(item.noticeID) {
			return errorPlanSettled
		}
	}
	if !current.sourceEnabled(a.Source) {
		return errorSourceDisabled
	}
	if item.kind == alert.KindResolved && !current.policy.NotifyResolved {
		return errorResolvedDisabled
	}
	decision := current.route(a)
	if decision.BelowMinSeverity {
		return errorBelowMinSeverity
	}
	if !slices.ContainsFunc(decision.Deliverable(), func(r *database.NotifyReceiver) bool { return r.ID == receiverID }) {
		return errorNotRouted
	}
	if silence.Match(current.silences, a, now) != 0 {
		return errorSilenced
	}
	return ""
}

// routedAlert 这一项当时是按哪条告警路由的（说明跟着事件的告警走），严重度取当时的：
// 之后告警升级、改走别的规则，不算配置改了。没记下当时严重度的（重启后恢复、告警已结束）取告警现在的
func (p *AlertPipeline) routedAlert(item batchItem) *alert.Alert {
	var a *alert.Alert
	severity := item.severity
	if item.noticeID != "" {
		ctx, cancel := p.storeContext()
		row, err := p.repos.Notices.Get(ctx, item.noticeID)
		cancel()
		if err != nil || row == nil {
			return nil
		}
		a, _ = p.incidentAlertOf(row.IncidentID)
		severity = alert.Severity(row.Severity)
	} else if state := p.alerts[item.fingerprint]; state != nil {
		current := state.alert
		a = &current
	} else {
		ctx, cancel := p.storeContext()
		row, err := p.repos.Alerts.Get(ctx, item.fingerprint)
		cancel()
		if err != nil || row == nil {
			return nil
		}
		stored := alertFromRow(row)
		a = &stored
	}
	if a != nil && severity != "" {
		a.Severity = severity
	}
	return a
}
