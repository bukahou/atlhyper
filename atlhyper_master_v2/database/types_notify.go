// atlhyper_master_v2/database/types_notify.go
// 通知模块的持久化模型：策略、告警、送达记录、接收人、路由规则、静默
package database

import "time"

// NotifyPolicy 全局通知策略（单行）
type NotifyPolicy struct {
	IncidentAlertsEnabled bool   // 事件是否产生告警
	MinSeverity           string // 默认策略下，低于此严重度的告警不通知
	NotifyResolved        bool   // 是否发恢复通知
	WarningFlapThreshold  int    // 警告级事件 24 小时内发生几次才通知；0 = 不通知
	GroupWaitSeconds      int
	GroupIntervalSeconds  int
	RepeatIntervalSeconds int
	K8sEventAlertsEnabled bool    // 旧的逐条 K8s 事件告警
	DefaultReceiverIDs    []int64 // 没有规则命中时发给谁；空 = 全部已启用的接收人
	// 反复的合并：恢复通知发出后这么久内又触发算反复（0 = 不合并）；反复中的恢复要稳定这么久才发；
	// 「反复出现」至多这么久一条
	ReoccurWindowSeconds         int
	ReoccurSettleSeconds         int
	ReoccurNoticeIntervalSeconds int
	UpdatedAt                    time.Time
}

// DefaultNotifyPolicy 策略的出厂值；库里还没有策略行时即为生效值
func DefaultNotifyPolicy() *NotifyPolicy {
	return &NotifyPolicy{
		IncidentAlertsEnabled: true,
		MinSeverity:           "low",
		NotifyResolved:        true,
		WarningFlapThreshold:  3,
		GroupWaitSeconds:      30,
		GroupIntervalSeconds:  300,
		RepeatIntervalSeconds: 14400,
		K8sEventAlertsEnabled: false,
		DefaultReceiverIDs:    []int64{},

		ReoccurWindowSeconds:         3600,
		ReoccurSettleSeconds:         1800,
		ReoccurNoticeIntervalSeconds: 1800,
	}
}

// NotifyAlert 告警表的一行
type NotifyAlert struct {
	Fingerprint string
	Source      string
	ClusterID   string
	Severity    string
	Status      string // firing / resolved
	Kind        string // 最近一次变化
	Title       string
	Summary     string
	// SummaryFacts Summary 那一句的结构化内容（alert.SummaryFacts 的 JSON）；没有为空串
	SummaryFacts string
	Labels       map[string]string
	Details      map[string]string
	StartsAt     time.Time
	EndsAt       *time.Time
	UpdatedAt    time.Time

	LastNotifiedAt *time.Time // 最近一次进入发送（含「没有接收人」）的时刻
	// LastNotifiedKind / LastNotifiedSeverity 本次持续期间最近一次已通知的变化与当时的严重度；
	// 空 = 这次持续还没有通知过任何人
	LastNotifiedKind     string
	LastNotifiedSeverity string
	NotifyCount          int    // 累计发出的通知数（不含「没有接收人」）
	SuppressedBy         string // 被什么抑制（pipeline.SuppressedBy*，如 cluster-offline、maintenance-window）；空 = 没有
	SilencedBy           int64  // 命中的静默 id；0 = 没有

	// 反复的合并：Reoccurrences 恢复通知发出（或压着）后短时间内又触发的次数（这一轮反复里的第几次）；
	// ReoccurNotifiedAt 最近一次发「反复出现」的时刻；ResolveHeldUntil 恢复通知压到这时再发（nil = 没压着）；
	// SettledAt 这次结束、不再有通知要发的时刻（恢复通知交出去，或压着的恢复到点后不用发）
	Reoccurrences     int
	ReoccurNotifiedAt *time.Time
	ResolveHeldUntil  *time.Time
	SettledAt         *time.Time

	// WorsenedAt 它自己坏到现在这样（现在的严重度）的时刻；FirstToldAt、ChangeToldAt 这次持续第一次、
	// 最近一次（重复提醒不算）通知人的时刻。判断源头那一条能不能替它说；加这几项之前的行为 nil，按 StartsAt 算
	WorsenedAt   *time.Time
	FirstToldAt  *time.Time
	ChangeToldAt *time.Time
}

// NotifyAlertQueryOpts 告警列表的查询条件
type NotifyAlertQueryOpts struct {
	Status    string // 空 = 全部
	ClusterID string // 空 = 全部
	Limit     int
	Offset    int
}

// 送达记录的状态
const (
	NotifyDeliveryPending    = "pending"     // 已建批次，尚未发出
	NotifyDeliverySuccess    = "success"     // 发送成功
	NotifyDeliveryFailed     = "failed"      // 发送失败，等待重试
	NotifyDeliveryAbandoned  = "abandoned"   // 重试用尽，或接收人已不可用
	NotifyDeliveryNoReceiver = "no-receiver" // 没有任何可用接收人
)

// NotifyDelivery 送达记录：一条告警发给一个接收人的一次通知
type NotifyDelivery struct {
	ID           int64
	BatchID      string // 同一条消息里的告警共用一个批次号
	Fingerprint  string
	AlertTitle   string
	TitleCode    string            // 标题代码（alert.Title*）；旧行为空，界面照 AlertTitle 原文显示
	TitleParams  map[string]string // 标题的参数
	What         string            // 出了什么事（aiops.IncidentWhat 的 JSON）；不是事件的、一组合成的、旧行为空，标题按 TitleCode 写
	ReceiverID   int64             // 0 = 没有接收人
	ReceiverName string
	ReceiverType string
	Kind         string // firing / escalated / recurred / flapping / resolved / repeat
	Status       string
	Attempts     int
	LastError    string
	ErrorKind    string // 失败的类别（channel.SendError*）；没有失败为空
	IncidentID   string // 对应的事件；不是事件的告警为空
	// Reoccurrences 种类为反复出现时这一轮反复里第几次坏，第一次也算（与发出去的消息同一个数）；其余种类与改版前的记录为 0
	Reoccurrences int
	NextAttemptAt *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NotifyDeliveryResult 一个批次的一次发送结果
type NotifyDeliveryResult struct {
	Status        string
	Attempts      int
	LastError     string
	ErrorKind     string
	NextAttemptAt *time.Time
	UpdatedAt     time.Time
	// Message 这一次发出去的消息；nil = 没渲染出消息（接收人已删、告警已不在等），已存的消息不动
	Message *NotifyDeliveryMessage
}

// NotifyDeliveryMessage 发出去的消息（与发给接收人的完全相同）；没存过的记录为空串
type NotifyDeliveryMessage struct {
	Subject string
	Body    string
	Format  string // text / markdown / html（channel.Message.Format）
}

// NotifyDeliveryQueryOpts 送达记录的查询条件
type NotifyDeliveryQueryOpts struct {
	Fingerprint string // 空 = 全部
	Status      string // 空 = 全部
	Limit       int
	Offset      int
}

// 接收人类型
const (
	NotifyReceiverSlack = "slack"
	NotifyReceiverEmail = "email"
)

// NotifyReceiver 接收人。
//
// 配置整份加密后落库，仓库读出时解密（Slack 的 Webhook 地址是凭据）。
// 两者按 Type 只有一个非 nil；配置解不开时两者都为 nil
type NotifyReceiver struct {
	ID        int64
	Name      string
	Type      string // slack / email
	Enabled   bool
	Slack     *SlackConfig
	Email     *EmailConfig
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SlackConfig Slack 配置
type SlackConfig struct {
	WebhookURL string `json:"webhookUrl"`
}

// EmailConfig 邮件接收人的配置：只有收件人。发件服务器见全局发件设置 NotifySMTP
type EmailConfig struct {
	ToAddresses []string `json:"toAddresses"`
}

// NotifySMTP 全局发件设置（单行）。整份加密后落库，仓库读出时解密
type NotifySMTP struct {
	Host        string    `json:"host"`
	Port        int       `json:"port"`
	User        string    `json:"user"`
	Password    string    `json:"password"`
	TLS         bool      `json:"tls"`
	FromAddress string    `json:"fromAddress"` // 空 = 使用 User
	UpdatedAt   time.Time `json:"-"`
	// Deployed 由部署配置给的（MASTER_SMTP_*），不是库里存的：在本系统里改不了，User 也算凭据
	Deployed bool `json:"-"`
}

// Configured 主机、端口、账号、密码都已配置，才能发信
func (s *NotifySMTP) Configured() bool {
	return s != nil && s.Host != "" && s.Port != 0 && s.User != "" && s.Password != ""
}

// NotifyRule 路由规则
type NotifyRule struct {
	ID          int64
	Name        string
	Position    int // 匹配顺序，从小到大
	Enabled     bool
	ClusterIDs  []string // 空 = 全部集群
	Sources     []string // 空 = 全部来源
	MinSeverity string
	ReceiverIDs []int64
	// Unreadable 库里存的集群、来源或接收人读不出来：这三样空着的意思是「全部」「不发」，不能当成空，发通知时跳过这条规则
	Unreadable bool
	// 三个时间参数为 nil 时用策略里的全局值
	GroupWaitSeconds      *int
	GroupIntervalSeconds  *int
	RepeatIntervalSeconds *int
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// NotifySilence 静默
type NotifySilence struct {
	ID        int64
	ClusterID string // 空 = 全部集群
	Namespace string // 空 = 全部命名空间
	Subject   string // 空 = 全部主体；填了则精确匹配主体键
	StartsAt  time.Time
	EndsAt    time.Time
	Comment   string
	CreatedBy string
	CreatedAt time.Time
}
