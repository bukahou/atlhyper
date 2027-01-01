// incident_cogroup.go 同组的事件：一次发布或同一原因带出的几起归在一起，自动调查只做代表的那一起。

package aiops

import "time"

// IncidentCoGroup 同一时刻一起出问题的一组：同一个集群、同一条检测（同一项自带检测，或同一条告警条件）、
// 开立时间彼此相隔不超过 model.CoGroupWindowSeconds、至少 model.CoGroupMinIncidents 起（规则在 detect/aiops/cogroup）。
// 一组只自动调查、自动起草复盘代表那一起，通知合成一条
type IncidentCoGroup struct {
	// ID 组编号 = 代表那一起的事件号（调查与复盘在它那里）
	ID string `json:"id"`
	// Representative 这一起是不是代表
	Representative bool `json:"representative"`
	// Size 组里一共几起（含代表）
	Size int `json:"size"`
	// Apps 一个原因弄坏一片的几种：真的坏了几个应用（同一个应用的几起算一个，与通知里写的同一个数）；其余为 0
	Apps int `json:"apps"`
	// Alike 各处是不是同一类毛病（AlikeTroubles）；不是同一分钟一起坏的几种一律为真
	Alike bool `json:"alike"`
	// Ongoing 其中还在进行的几起（含代表）：代表好了、它不为 0 时，里面还有没跟着好的
	Ongoing int `json:"ongoing"`
	// Kind 哪一种组（model.CoGroupKind*）：simultaneous 同一时刻同一条检测一起触发；replicas 同一组副本先后出同样的事；
	// node 节点不就绪或重启时出的事；release 同一次发布带出的几起；together 本来互不相干的几处同一分钟一起坏；
	// entry 从外面进来都要经过的组件坏了、一起打不开的几个入口；dependency 被同一个数据库、外部地址拖慢或拖出错的几起
	Kind string `json:"kind"`
	// Release kind = release 时：是哪一次发布（同步的应用与提交号）；其余为 nil
	Release *SyncedRelease `json:"release"`
	// Shared 它们共同的那一处：entry 是那个组件，dependency 是那个数据库或外部地址，together 是都和它有关的一处（说不出为 nil）；其余为 nil
	Shared *SharedObject `json:"shared"`
	// WindowSeconds 开立时间相隔多久之内算一组（simultaneous = model.CoGroupWindowSeconds，replicas = model.ReplicaGroupWindowSeconds）
	WindowSeconds int `json:"windowSeconds"`
	// Members 组里各起（含代表，按开立先后）：详情总给；列表只在折叠视图、且这一起是代表时给，其余为空数组
	Members []IncidentLinkRef `json:"members"`
	// OpenedAt 组里各起开立的时刻（事件号 → 时刻；只在服务端用：调查结论之后又有几起加入）
	OpenedAt map[string]time.Time `json:"-"`
}

// SharedObject 几起共同的那一处
type SharedObject struct {
	// Kind Shared* 之一；共同的入口写那个组件的类型（deployment、daemonset……）
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Address 数据库在哪个地址：没有库名、或同名的不止一处时才写；其余为空串
	Address string `json:"address"`
	// Source 它就是源头；假 = 只看得出都和它有关，源头还不知道
	Source bool `json:"source"`
}

// Title 给人看的名字：有命名空间的带上（shop/cart），要写地址的数据库带上地址（redis@cache.shop）
func (s *SharedObject) Title() string {
	switch {
	case s.Address != "":
		return s.Name + "@" + s.Address
	case s.Namespace != "":
		return s.Namespace + "/" + s.Name
	}
	return s.Name
}

// 共同的那一处是什么（SharedObject.Kind）
const (
	SharedDatabase  = "database"  // 都调用同一个数据库（Name 是「种类:库名」）
	SharedExternal  = "external"  // 都调用集群外面的同一个地址
	SharedService   = "service"   // 都调用同一个服务
	SharedNode      = "node"      // 都在同一台节点上
	SharedRelease   = "release"   // 都在同一个命名空间里刚一起发布过（Name 是命名空间）
	SharedNamespace = "namespace" // 都在同一个命名空间里（Name 是命名空间）
)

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
