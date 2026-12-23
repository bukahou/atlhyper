// incident_cogroup.go 同组的事件：一次发布或同一原因带出的几起归在一起，自动调查只做代表的那一起。

package aiops

import "time"

// IncidentCoGroup 同一时刻一起出问题的一组：同一个集群、同一条检测（同一项自带检测，或同一条告警条件）、
// 开立时间彼此相隔不超过 model.CoGroupWindowSeconds、至少 model.CoGroupMinIncidents 起（规则在 aiops/cogroup）。
// 一组只自动调查、自动起草复盘代表那一起，通知合成一条
type IncidentCoGroup struct {
	// ID 组编号 = 代表那一起的事件号（调查与复盘在它那里）
	ID string `json:"id"`
	// Representative 这一起是不是代表
	Representative bool `json:"representative"`
	// Size 组里一共几起（含代表）
	Size int `json:"size"`
	// Kind 哪一种组（model.CoGroupKind*）：simultaneous 同一时刻同一条检测一起触发；replicas 同一组副本先后出同样的事；
	// node 节点不就绪或重启时出的事；release 同一次发布带出的几起
	Kind string `json:"kind"`
	// Release kind = release 时：是哪一次发布（同步的应用与提交号）；其余为 nil
	Release *SyncedRelease `json:"release"`
	// WindowSeconds 开立时间相隔多久之内算一组（simultaneous = model.CoGroupWindowSeconds，replicas = model.ReplicaGroupWindowSeconds）
	WindowSeconds int `json:"windowSeconds"`
	// Members 组里各起（含代表，按开立先后）：详情总给；列表只在折叠视图、且这一起是代表时给，其余为空数组
	Members []IncidentLinkRef `json:"members"`
	// OpenedAt 组里各起开立的时刻（事件号 → 时刻；只在服务端用：调查结论之后又有几起加入）
	OpenedAt map[string]time.Time `json:"-"`
}

// IncidentCoGroupMember 一起事件归进了某一组（发给订阅者：通知模块据此把一组的通知合成一条）。
// 启动时把库里没关闭的组员逐条再发一次
type IncidentCoGroupMember struct {
	ClusterID  string
	IncidentID string
	GroupID    string // 代表的事件号
	Subject    string
	// Rule 哪条检测：detector:<项> / condition:<编号>（cogroup.RuleOf）
	Rule string
	// Closed 这个组员的事件关闭了（只带 ClusterID、IncidentID、GroupID）：组的关系不再变，订阅者可以不再记着它
	Closed bool
	// Restored 启动时从库里放回的（不是这一刻新加入的）
	Restored bool
}

// CoGroupHold 一起事件的自动调查等到什么时候再定（Until 为零 = 不用等），以及它在不在组里、是不是代表、是哪一种组
type CoGroupHold struct {
	Until          time.Time
	GroupID        string
	Representative bool
	Kind           string // model.CoGroupKind*；不在组里为空串
}

// SyncedRelease 一次由同步带来、带提交号的发布（同一次发布带出的几起按它归组）
type SyncedRelease struct {
	Origin   string `json:"origin"`   // 谁做的（变更的来源码，现在只有 argocd）
	App      string `json:"app"`      // 同步的应用
	Revision string `json:"revision"` // 提交号（前 7 位）
}
