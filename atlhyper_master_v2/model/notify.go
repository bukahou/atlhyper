// atlhyper_master_v2/model/notify.go
// 通知设置页的响应模型：策略、当前告警、送达记录、接收人、路由规则、静默
//
// 时间一律是 RFC 3339 字符串（UTC），「没有」时为空串；列表恒为数组（不为 null）
package model

import (
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// NotifyPolicy 全局通知策略
type NotifyPolicy struct {
	IncidentAlertsEnabled bool    `json:"incidentAlertsEnabled"`
	MinSeverity           string  `json:"minSeverity"`           // 低于此严重度的告警不通知（默认策略下）
	NotifyResolved        bool    `json:"notifyResolved"`        // 是否发恢复通知
	WarningFlapThreshold  int     `json:"warningFlapThreshold"`  // 警告级事件 24 小时内发生几次才通知；0 = 不通知
	GroupWaitSeconds      int     `json:"groupWaitSeconds"`      // 分组等待
	GroupIntervalSeconds  int     `json:"groupIntervalSeconds"`  // 分组间隔
	RepeatIntervalSeconds int     `json:"repeatIntervalSeconds"` // 重复提醒间隔
	K8sEventAlertsEnabled bool    `json:"k8sEventAlertsEnabled"` // 旧的逐条 K8s 事件告警
	DefaultReceiverIDs    []int64 `json:"defaultReceiverIds"`    // 没有规则命中时发给谁；空 = 全部已启用的接收人
	// 反复的合并：恢复通知发出后多久内又触发算反复（0 = 不合并）、反复中的恢复要稳定多久才发、「反复出现」至多多久一条
	ReoccurWindowSeconds         int `json:"reoccurWindowSeconds"`
	ReoccurSettleSeconds         int `json:"reoccurSettleSeconds"`
	ReoccurNoticeIntervalSeconds int `json:"reoccurNoticeIntervalSeconds"`
}

// NotifyAlert 一条告警
type NotifyAlert struct {
	Fingerprint    string `json:"fingerprint"`
	Source         string `json:"source"` // incident / heartbeat / telemetry / k8s_event / probe
	ClusterID      string `json:"clusterId"`
	Severity       string `json:"severity"` // low / medium / high / critical
	Status         string `json:"status"`   // firing / resolved
	Kind           string `json:"kind"`     // 最近一次变化：firing / escalated / recurred / flapping / resolved
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	Subject        string `json:"subject"`        // 主体键；心跳告警为空
	IncidentID     string `json:"incidentId"`     // 对应的事件号；不是事件告警时为空
	StartsAt       string `json:"startsAt"`       // RFC 3339
	EndsAt         string `json:"endsAt"`         // 持续中为空串
	LastNotifiedAt string `json:"lastNotifiedAt"` // 还没通知过为空串
	NotifyCount    int    `json:"notifyCount"`
	SuppressedBy   string `json:"suppressedBy"` // 被什么抑制（cluster-offline / root-incident / co-group / root-covered / maintenance-window）；空 = 没有
	SilencedBy     int64  `json:"silencedBy"`   // 命中的静默 id；0 = 没有
}

// NotifyTitle 送达记录的标题：代码（incident_risk / agent_offline / telemetry_gap / probe_unreachable / cert_expiring / k8s_event）与参数
type NotifyTitle struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params"`
}

// NotifyDelivery 一条送达记录
type NotifyDelivery struct {
	ID          int64  `json:"id"`
	BatchID     string `json:"batchId"`
	Fingerprint string `json:"fingerprint"`
	AlertTitle  string `json:"alertTitle"` // 标题原文（发出去的消息用的文字）；界面优先按 Title 写
	// Title 标题的代码与参数，界面按自己的语言写成句子；改版前的旧记录没有，为 nil（照 AlertTitle 显示）
	Title *NotifyTitle `json:"title"`
	// What 出了什么事（与事件列表同一种结构）：有它时标题写它，对象仍取 Title 的参数；不是事件的、一组合成的、改版前的为 null
	What         *aiops.IncidentWhat `json:"what"`
	ReceiverID   int64               `json:"receiverId"`   // 没有接收人时为 0
	ReceiverName string              `json:"receiverName"` // 没有接收人时为空串
	ReceiverType string              `json:"receiverType"` // 没有接收人时为空串
	Kind         string              `json:"kind"`         // firing / escalated / recurred / flapping / resolved / repeat
	Status       string              `json:"status"`       // pending / success / failed / abandoned / no-receiver
	Attempts     int                 `json:"attempts"`
	LastError    string              `json:"lastError"`
	ErrorKind    string              `json:"errorKind"`  // 失败的类别；没有失败为空串
	IncidentID   string              `json:"incidentId"` // 对应的事件；不是事件的告警为空串
	// Reoccurrences 种类为反复出现时这一轮反复里第几次坏（第一次也算）；其余种类与改版前的记录为 null
	Reoccurrences *int   `json:"reoccurrences"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// NotifyDeliveryMessage 一条送达记录发出去的消息（与发给接收人的完全相同；可能带条件名、阈值，只给有通知设置权限的人）
type NotifyDeliveryMessage struct {
	ID int64 `json:"id"`
	// Stored 存过消息：改版前的记录、没渲染出消息就放弃的为 false（以下三项为空串）
	Stored  bool   `json:"stored"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Format  string `json:"format"` // text / markdown / html
}

// NotifyReceiver 一个接收人。
//
// ⛔ 凭据（Webhook 地址）不在其中：只说明是否已配置
type NotifyReceiver struct {
	ID        int64              `json:"id"`
	Name      string             `json:"name"`
	Type      string             `json:"type"` // slack / email
	Enabled   bool               `json:"enabled"`
	Slack     *NotifySlackConfig `json:"slack,omitempty"`
	Email     *NotifyEmailConfig `json:"email,omitempty"`
	CreatedAt string             `json:"createdAt"`
	UpdatedAt string             `json:"updatedAt"`
	// LastDelivery 最近一次发给它的结果（列表里给）；还没发过为 null
	LastDelivery *NotifyReceiverLastDelivery `json:"lastDelivery"`
}

// NotifyReceiverLastDelivery 接收人「最近一次」
type NotifyReceiverLastDelivery struct {
	At        string `json:"at"`
	Status    string `json:"status"`    // 同发送记录
	ErrorKind string `json:"errorKind"` // 同发送记录；没有失败为空串
}

// NotifySlackConfig Slack 接收人的可见配置
type NotifySlackConfig struct {
	WebhookConfigured bool `json:"webhookConfigured"`
}

// NotifyEmailConfig 邮件接收人的可见配置：只有收件人（发件服务器见 NotifySMTP）
type NotifyEmailConfig struct {
	ToAddresses []string `json:"toAddresses"`
}

// NotifySMTP 全局发件设置。⛔ 密码不在其中：只说明是否已配置
type NotifySMTP struct {
	Configured bool `json:"configured"` // 主机、端口、账号、密码都已配置
	// FromDeployment 由部署配置给（MASTER_SMTP_*）：在本系统里只能看，user 也不给出（有的邮件服务拿访问密钥的编号当用户名）
	FromDeployment     bool    `json:"fromDeployment"`
	Host               string  `json:"host"`
	Port               int     `json:"port"`
	User               string  `json:"user"` // 由部署配置给的为空串
	TLS                bool    `json:"tls"`
	FromAddress        string  `json:"fromAddress"` // 空 = 使用 user
	PasswordConfigured bool    `json:"passwordConfigured"`
	UpdatedAt          *string `json:"updatedAt"` // 从没保存过、由部署配置给的 = null
	// AccountMails 最近给成员寄的信寄成没有，新的在前
	AccountMails []AccountMail `json:"accountMails"`
}

// AccountMail 给成员寄的一封信（验证码、邮箱被改了的通知）；⛔ 不写寄给谁、码是什么
type AccountMail struct {
	SentAt    string `json:"sentAt"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	ErrorKind string `json:"errorKind"` // 没寄成的类别（同投递记录，另有 hourly_limit）；没有失败为空串
}

// NotifyRule 一条路由规则
type NotifyRule struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Position    int      `json:"position"`
	Enabled     bool     `json:"enabled"`
	ClusterIDs  []string `json:"clusterIds"` // 空 = 全部集群
	Sources     []string `json:"sources"`    // 空 = 全部来源
	MinSeverity string   `json:"minSeverity"`
	ReceiverIDs []int64  `json:"receiverIds"` // 空 = 命中后不发给任何人
	// Receivers 这些接收人的名字与类型（查询层补上，页面直接显示，不再拿接收人清单自己对）；已删除的不在这里，在 MissingReceiverIDs
	Receivers             []NotifyReceiverRef `json:"receivers"`
	MissingReceiverIDs    []int64             `json:"missingReceiverIds"`
	Unreadable            bool                `json:"unreadable"`            // 存下的集群、来源或接收人读不出来：现在不用这条，重新保存一次就好
	GroupWaitSeconds      *int                `json:"groupWaitSeconds"`      // null = 用策略里的全局值
	GroupIntervalSeconds  *int                `json:"groupIntervalSeconds"`  // null = 用策略里的全局值
	RepeatIntervalSeconds *int                `json:"repeatIntervalSeconds"` // null = 用策略里的全局值
	CreatedAt             string              `json:"createdAt"`
	UpdatedAt             string              `json:"updatedAt"`
}

// NotifyRuleMatchResult 试匹配的结果
type NotifyRuleMatchResult struct {
	MatchedRule      *NotifyRuleRef      `json:"matchedRule"`      // null = 走默认策略
	Receivers        []NotifyReceiverRef `json:"receivers"`        // 规则（或默认策略）指向的接收人，含已停用的
	BelowMinSeverity bool                `json:"belowMinSeverity"` // 默认策略下严重度不到 minSeverity，不会发送
}

// NotifyRuleRef 规则的简要信息
type NotifyRuleRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// NotifyReceiverRef 接收人的简要信息
type NotifyReceiverRef struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

// NotifySilence 一条静默
type NotifySilence struct {
	ID        int64  `json:"id"`
	ClusterID string `json:"clusterId"` // 空 = 全部集群
	Namespace string `json:"namespace"` // 空 = 全部命名空间
	Subject   string `json:"subject"`   // 空 = 全部主体
	StartsAt  string `json:"startsAt"`
	EndsAt    string `json:"endsAt"`
	Comment   string `json:"comment"`
	CreatedBy string `json:"createdBy"`
	CreatedAt string `json:"createdAt"`
	State     string `json:"state"` // pending（未开始）/ active / expired
}

// NotifyReceiverInUseError 要删除的接收人仍被引用
type NotifyReceiverInUseError struct {
	Rules         []string // 引用它的路由规则的名字
	DefaultPolicy bool     // 默认策略也在用
}

func (e *NotifyReceiverInUseError) Error() string {
	var references []string
	for _, rule := range e.Rules {
		references = append(references, "路由规则「"+rule+"」")
	}
	if e.DefaultPolicy {
		references = append(references, "默认策略")
	}
	return "接收人仍被引用，不能删除：" + strings.Join(references, "、")
}
