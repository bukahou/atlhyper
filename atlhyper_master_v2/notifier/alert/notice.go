package alert

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Notice 说明类消息：事件处理过程中的一步（认领、转交、放手、方案的结果）。
//
// 它不是告警：没有持续与结束，不去重，不重复提醒，发一次就完。
// 路由与静默跟着它所在事件的告警走；那起事件从没通知过人时不发（收件人没听说过这起事件）
type Notice struct {
	ID         string
	Kind       aiops.ActivityKind
	IncidentID string
	Details    map[string]string // 结构化字段，键见下方 NoticeDetail*；消息文字在渲染时由它写成
	CreatedAt  time.Time
	// Waiting 在等人批准的几份方案（aiops.ActivityPlanWaiting）；存进 Details 里（NoticeDetailPlansWaiting）
	Waiting []aiops.WaitingPlan
	// About 这几份方案各是为了哪起事件：事件号 → 那起事件的告警。发出时由管道取现在的，不落库
	About map[string]*Alert

	// 以下由管道在发出时从事件的告警上取下（路由、送达记录与消息显示用）
	ClusterID string
	Severity  Severity
	Subject   string // 事件的主体键
	Title     string // 事件告警的标题
	// TitleCode / TitleParams 事件告警的标题代码与参数（送达记录用，见 TitlePhraseOf）
	TitleCode   string
	TitleParams map[string]string
}

// 说明的详情键
const (
	NoticeDetailActor      = "actor"      // 谁做的
	NoticeDetailTo         = "to"         // 转交给谁
	NoticeDetailNote       = "note"       // 转交时的留言
	NoticeDetailPlanID     = "planId"     // 方案编号
	NoticeDetailPlanTitle  = "planTitle"  // 方案标题
	NoticeDetailPlanTarget = "planTarget" // 方案改的对象
	NoticeDetailPlanCode   = "planCode"   // 方案结果的说明代码
	NoticeDetailPlanChange = "planChange" // 方案的改动类型（抓剖析的按它写）
	// NoticeDetailTakenOverKind / NoticeDetailTakenOverBy 对象被谁接管了、所以停下（model.PlanTaken*，与是谁）
	NoticeDetailTakenOverKind = "planTakenOverKind"
	NoticeDetailTakenOverBy   = "planTakenOverBy"
	// NoticeDetailPlanTakenOver 同上，以前的说明写成了一句：只读不写
	NoticeDetailPlanTakenOver = "planTakenOver"
	// NoticeDetailPlanExecution 这一步说的那条指令执行没有、凭什么知道的（model.PlanExec*）
	NoticeDetailPlanExecution = "planExecution"
	// NoticeDetailRepositoryFrom / NoticeDetailRepositoryTo 换镜像时镜像仓库也变了：原来的与换成的（全名）
	NoticeDetailRepositoryFrom = "planRepositoryFrom"
	NoticeDetailRepositoryTo   = "planRepositoryTo"
	// NoticeDetailPlansWaiting 在等人批准的几份方案（[]aiops.WaitingPlan 的 JSON）
	NoticeDetailPlansWaiting = "plansWaiting"
)

// Detail 取详情值；没有时返回空串
func (n *Notice) Detail(key string) string { return n.Details[key] }

// noticeFingerprintPrefix 说明在送达记录里的指纹前缀（与告警指纹 incident: / heartbeat: 等区分）
const noticeFingerprintPrefix = "notice:"

// NoticeFingerprint 说明在送达记录里的指纹
func NoticeFingerprint(id string) string { return noticeFingerprintPrefix + id }

// NoticeIDOf 送达记录的指纹是不是一条说明；是的话返回它的编号
func NoticeIDOf(fingerprint string) (string, bool) {
	if !strings.HasPrefix(fingerprint, noticeFingerprintPrefix) {
		return "", false
	}
	return strings.TrimPrefix(fingerprint, noticeFingerprintPrefix), true
}
