// atlhyper_master_v2/notifier/pipeline/notice.go
// 说明类消息（认领、转交、放手、方案的结果）：跟着事件告警的路由与静默走，每个接收人一个批次立刻发；
// 不进分组、不去重、不重复提醒，也不改事件告警的任何状态
package pipeline

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/notify/notifier/routing"
	"AtlHyper/atlhyper_master/notify/notifier/silence"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// SubmitNotice 提交一条说明。只做入队，立即返回；队列满（或管道已停止）时丢弃并返回 false
func (p *AlertPipeline) SubmitNotice(n alert.Notice) bool {
	return p.offer(submission{notice: &n})
}

// dispatchNotice 一条说明的去向。按顺序：
//
//   - 事件的告警从没通知过任何人（没升级过、被压住、不到严重度门槛、没有接收人）：不发，收件人没听说过这起事件
//   - 事件告警被策略关掉、事件此刻被静默、按事件告警的路由不到严重度门槛：不发
//   - 其余发给事件告警路由到的接收人；没有可用接收人时记一条 no-receiver
func (p *AlertPipeline) dispatchNotice(n alert.Notice, current *settings, now time.Time) {
	if n.Kind == aiops.ActivityPlanWaiting {
		p.holdPlanWaiting(n, current, now) // 等分组、合成一条
		return
	}
	incident, announced := p.incidentAlertOf(n.IncidentID)
	if incident == nil || !announced {
		return
	}
	if !current.sourceEnabled(incident.Source) || silence.Match(current.silences, incident, now) != 0 {
		return
	}
	decision := current.route(incident)
	if decision.BelowMinSeverity {
		return
	}

	aboutIncident(&n, incident, now)
	if p.storeNotice(&n) {
		p.sendNotice(n, decision.RuleID(), current, now)
	}
}

// aboutIncident 从事件的告警上取下路由、送达记录与消息要用的几项
func aboutIncident(n *alert.Notice, incident *alert.Alert, now time.Time) {
	n.ClusterID, n.Severity, n.Title = incident.ClusterID, incident.Severity, incident.Title
	code, params := alert.TitlePhraseOf(*incident)
	n.TitleCode, n.TitleParams = code, alert.NoticeTitleParams(params, *n)
	n.Subject = incident.Label(alert.LabelSubject)
	if n.CreatedAt.IsZero() {
		n.CreatedAt = now
	}
}

// storeNotice 给一条说明编号并落库：重试与重启后接着发时从库里取内容。落不了库就不发（送达记录会指向一条不存在的说明）
func (p *AlertPipeline) storeNotice(n *alert.Notice) bool {
	id, err := newNoticeID()
	if err != nil {
		log.Error("生成说明编号失败，本条说明未发送", "incident", n.IncidentID, "kind", n.Kind, "err", err)
		return false
	}
	n.ID = id
	row, err := noticeRow(n)
	if err == nil {
		ctx, cancel := p.storeContext()
		defer cancel()
		err = p.repos.Notices.Create(ctx, row)
	}
	if err != nil {
		log.Error("说明落库失败，本条说明未发送", "incident", n.IncidentID, "kind", n.Kind, "err", err)
		return false
	}
	return true
}

// sendNotice 一条已经落库的说明交给这条规则的接收人：每人一个批次，写送达记录
func (p *AlertPipeline) sendNotice(n alert.Notice, ruleID int64, current *settings, now time.Time) {
	receivers := routing.ReceiversForRule(current.policy, current.rules, current.receivers, ruleID)
	item := batchItem{fingerprint: alert.NoticeFingerprint(n.ID), kind: alert.Kind(n.Kind), noticeID: n.ID}
	if len(receivers) == 0 {
		p.recordNoticeDelivery(newBatchID(), nil, &n, database.NotifyDeliveryNoReceiver, now)
		p.warnNoReceiver(n.ClusterID, 1)
		return
	}
	for _, receiver := range receivers {
		batchID := newBatchID()
		p.recordNoticeDelivery(batchID, receiver, &n, database.NotifyDeliveryPending, now)
		p.batchSeq++
		p.batches[batchID] = &batchState{id: batchID, seq: p.batchSeq, receiverID: receiver.ID, items: []batchItem{item}, nextAttemptAt: now}
	}
}

// incidentAlertOf 事件的告警（持续中的在内存里，已结束的从库里取）与它有没有通知过人
func (p *AlertPipeline) incidentAlertOf(incidentID string) (*alert.Alert, bool) {
	fingerprint := alert.IncidentFingerprint(incidentID)
	if state := p.alerts[fingerprint]; state != nil {
		a := state.alert
		return &a, state.notifyCount > 0
	}
	ctx, cancel := p.storeContext()
	defer cancel()
	row, err := p.repos.Alerts.Get(ctx, fingerprint)
	if err != nil {
		log.Error("读取事件告警失败，本条说明未发送", "incident", incidentID, "err", err)
		return nil, false
	}
	if row == nil {
		return nil, false
	}
	a := alertFromRow(row)
	return &a, row.NotifyCount > 0
}

// recordNoticeDelivery 为一条说明写送达记录。receiver 为 nil 表示没有接收人
func (p *AlertPipeline) recordNoticeDelivery(batchID string, receiver *database.NotifyReceiver, n *alert.Notice, status string, now time.Time) {
	ctx, cancel := p.storeContext()
	defer cancel()
	delivery := &database.NotifyDelivery{
		BatchID: batchID, Fingerprint: alert.NoticeFingerprint(n.ID), AlertTitle: n.Title, TitleCode: n.TitleCode, TitleParams: n.TitleParams,
		Kind: string(n.Kind), Status: status, CreatedAt: now, UpdatedAt: now,
	}
	if receiver != nil {
		delivery.ReceiverID, delivery.ReceiverName, delivery.ReceiverType = receiver.ID, receiver.Name, receiver.Type
	}
	if err := p.repos.Deliveries.Create(ctx, delivery); err != nil {
		log.Error("送达记录落库失败", "fingerprint", delivery.Fingerprint, "err", err)
	}
}

// renderNotice 一条说明的消息；说明已不在库里时返回放弃的原因
func (p *AlertPipeline) renderNotice(id, receiverType string, now time.Time) (*channel.Message, string) {
	ctx, cancel := p.storeContext()
	row, err := p.repos.Notices.Get(ctx, id)
	cancel()
	if err != nil {
		return nil, "read notice: " + err.Error()
	}
	if row == nil {
		return nil, "说明已不存在"
	}
	n := noticeFromRow(row)
	if n.Kind == aiops.ActivityPlanWaiting && !p.refreshPlansWaiting(n) {
		return nil, stopReasonText[errorPlanSettled]
	}
	message, err := p.renderer.RenderNotice(receiverType, n, now)
	if err != nil {
		return nil, "render: " + err.Error()
	}
	return message, ""
}

// noticeID 批次是不是一条说明；是的话返回它的编号（说明的批次只有一项）
func (b *batchState) noticeID() string {
	if len(b.items) == 1 {
		return b.items[0].noticeID
	}
	return ""
}

func noticeRow(n *alert.Notice) (*database.NotifyNotice, error) {
	details := n.Details
	if len(n.Waiting) > 0 {
		raw, err := json.Marshal(n.Waiting)
		if err != nil {
			return nil, err
		}
		details = withDetail(details, alert.NoticeDetailPlansWaiting, string(raw))
	}
	return &database.NotifyNotice{
		ID: n.ID, Kind: string(n.Kind), ClusterID: n.ClusterID, IncidentID: n.IncidentID, Severity: string(n.Severity),
		Subject: n.Subject, Title: n.Title, Details: details, CreatedAt: n.CreatedAt,
	}, nil
}

func noticeFromRow(row *database.NotifyNotice) *alert.Notice {
	n := &alert.Notice{
		ID: row.ID, Kind: aiops.ActivityKind(row.Kind), IncidentID: row.IncidentID, Details: row.Details, CreatedAt: row.CreatedAt,
		ClusterID: row.ClusterID, Severity: alert.Severity(row.Severity), Subject: row.Subject, Title: row.Title,
	}
	if stored := row.Details[alert.NoticeDetailPlansWaiting]; stored != "" {
		if err := json.Unmarshal([]byte(stored), &n.Waiting); err != nil {
			log.Error("说明里在等批准的方案读不出来", "notice", row.ID, "err", err)
		}
	}
	return n
}

// newNoticeID 说明编号：n- 加 16 位随机十六进制
func newNoticeID() (string, error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "n-" + hex.EncodeToString(raw), nil
}
