// atlhyper_master_v2/model/notify_outline.go
// 通知设置的「现在会通知什么」：每一类事现在发不发、发到哪里
package model

// 「现在会通知什么」的结论
const (
	NotifyOutlineOK     = "ok"     // 出了事有人收得到
	NotifyOutlinePartly = "partly" // 有人收得到，但有的去处送不到
	NotifyOutlineNone   = "none"   // 出了事谁也收不到
	NotifyOutlineOff    = "off"    // 事件的通知关着
)

// 一条去处发不发
const (
	NotifyPathSends     = "sends"
	NotifyPathMuted     = "muted"     // 规则写明命中后不发给任何人
	NotifyPathBelowMin  = "below_min" // 没有规则命中，严重度又不到策略的门槛
	NotifyPathNobody    = "nobody"    // 该发，但没有一个接收人（还没建，或选的都删了）
	NotifyPathCannotGet = "cannot"    // 该发，但接收人都停用了或没配好
)

// 接收人收不到（或上次没收到）的原因
const (
	NotifyReceiverDisabled     = "disabled"
	NotifyReceiverNoWebhook    = "no_webhook"
	NotifyReceiverNoRecipients = "no_recipients"
	NotifyReceiverNoSMTP       = "no_smtp"
	NotifyReceiverUnsupported  = "unsupported"
	NotifyReceiverLastFailed   = "last_failed" // 照样会发，只是上一次没发成
)

// NotifyOutline 现在什么事会通知、发到哪里：拿每一类事去问管道分发时用的同一套规则
type NotifyOutline struct {
	State  string               `json:"state"`
	Topics []NotifyOutlineTopic `json:"topics"`
	// Reaches 出了事（事件）会送到的接收人，不重复
	Reaches []NotifyReceiverRef `json:"reaches"`
	// ActiveSilences / ActiveWindows 此刻生效的静默、正在里面的维护时段各几条：盖住的不通知
	ActiveSilences int `json:"activeSilences"`
	ActiveWindows  int `json:"activeWindows"`
	// LastDelivery 最近一次发出去的；从没发过为 null
	LastDelivery *NotifyOutlineDelivery `json:"lastDelivery"`
}

// NotifyOutlineTopic 一类事
type NotifyOutlineTopic struct {
	Source string `json:"source"` // incident / heartbeat / telemetry / k8s_event
	On     bool   `json:"on"`     // 策略里关着的为 false，paths 为空
	// Paths 重的在前；每一档严重度、每个集群只落在其中一条里
	Paths []NotifyOutlinePath `json:"paths"`
}

// NotifyOutlinePath 同一类事里去处相同的一部分
type NotifyOutlinePath struct {
	Severities []string `json:"severities"` // 从重到轻
	ClusterIDs []string `json:"clusterIds"` // 指明的集群；与 otherClusters 都空 = 全部集群
	// OtherClusters 含规则里没有单独提到的集群
	OtherClusters bool                    `json:"otherClusters"`
	Rules         []NotifyRuleRef         `json:"rules"`    // 是哪几条规则定的
	ByPolicy      bool                    `json:"byPolicy"` // 里面有没有规则命中、照策略发的
	Outcome       string                  `json:"outcome"`
	Receivers     []NotifyOutlineReceiver `json:"receivers"`
}

// NotifyOutlineReceiver 去处里的一个接收人
type NotifyOutlineReceiver struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Gets    bool   `json:"gets"`    // 现在收得到
	Problem string `json:"problem"` // 收不到（或上次没收到）的原因；没有为空串
}

// NotifyOutlineDelivery 最近一次发送
type NotifyOutlineDelivery struct {
	At           string `json:"at"`
	ReceiverName string `json:"receiverName"`
	Status       string `json:"status"` // 同发送记录
}
