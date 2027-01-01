package model

// CoGroupWindowSeconds 同一个集群、同一条检测（同一项自带检测，或同一条告警条件）开立的事件，开立时间彼此相隔不超过这么久算「同时发生」；
// 组成之后，从代表那一起开立起这么久之内再开立的同类事件也加入这一组
const CoGroupWindowSeconds = 120

// CoGroupMinIncidents 同时发生的同类事件至少几起才归成一组（只调查一次、通知合成一条）
const CoGroupMinIncidents = 3

// 同一组副本先后出同样的事（风险状态机开的事件）：同一个集群、同一个命名空间、同一个工作负载、同一种信号且原因相同、同一个容器名，
// 开立时间彼此相隔不超过 ReplicaGroupWindowSeconds 的达到 ReplicaGroupMinIncidents 起归成一组。
// 与入口同时失败那套分开定义：连锁故障（一台接一台被结束）比同一时刻一起失败慢得多
const (
	ReplicaGroupWindowSeconds   = 30 * 60
	ReplicaGroupMinIncidents    = 2
	ReplicaGroupHighAtIncidents = 3 // 组员达到这么多起时，组的严重度至少到「高」
)

// 节点不就绪或重启当根因：节点不就绪、或重启后回来不到 NodeDownSettleSeconds，这台节点算「出事」，开一起以节点为主体的事件；
// 这段时间里对象在这台节点上的事件（Pod 在这台节点上的工作负载 / Pod、端点里有这台节点上的 Pod 的 Service）归到以节点为代表的组，
// 只调查代表。组员要在节点那一起开立前后 NodeGroupWindowSeconds 之内开立；还没等到节点那一起时，组员的自动调查最多等 NodeGroupWaitSeconds
const (
	NodeDownSettleSeconds  = 3 * 60
	NodeDownRisk           = 0.7 // 节点那一起的风险（「高」那一档）：节点上的工作负载都受影响
	NodeGroupWindowSeconds = 15 * 60
	NodeGroupWaitSeconds   = 4 * 60
)

// 同一次发布带出的几起（风险状态机开的事件）：主体是工作负载（或服务，看它背后的工作负载），它在这一轮异常开始前 ReleaseLeadSeconds 之内
// （到开始后 ReleaseLagSeconds 为止：发布与异常常在同一份快照里先后被看到）有一次同步带来、带提交号的发布；
// 同一个集群里同一个同步应用、同一个提交的发布带出的、开立时间彼此相隔不超过 ReleaseGroupWindowSeconds 的
// 达到 ReleaseGroupMinIncidents 起归成一组。只认同步（Argo CD）记下的提交号：手动改、认不出来源的发布不归
const (
	ReleaseLeadSeconds        = 10 * 60
	ReleaseLagSeconds         = 60
	ReleaseGroupWindowSeconds = 5 * 60
	ReleaseGroupMinIncidents  = 2
)

// 一组是哪一种（IncidentCoGroup.kind）
const (
	CoGroupKindSimultaneous = "simultaneous" // 同一时刻同一条检测在几个对象上一起触发
	CoGroupKindReplicas     = "replicas"     // 同一组副本先后出同样的事
	CoGroupKindNode         = "node"         // 同一台节点出事（不就绪、重启，或集群底层出了问题）时一起出的几起（代表是节点那一起）
	CoGroupKindRelease      = "release"      // 同一次发布（同一个同步应用、同一个提交）带出的几起
	CoGroupKindTogether     = "together"     // 本来互不相干的几处同一分钟一起坏的：多半是同一个原因，源头还不知道
	CoGroupKindEntry        = "entry"        // 从外面进来都要经过的组件坏了，一起打不开的几个入口（代表是那个组件）
	CoGroupKindDependency   = "dependency"   // 都在同一刻被同一个数据库、外部地址拖慢或拖出错的几起（那一处自己没有事件）
)

// CoGroupKinds 全部组的种类（给模型的工具说明从它渲染）
var CoGroupKinds = []string{CoGroupKindSimultaneous, CoGroupKindReplicas, CoGroupKindNode, CoGroupKindRelease, CoGroupKindTogether, CoGroupKindEntry, CoGroupKindDependency}

// 一个原因弄坏一片（规则在 detect/aiops/onecause）：
//   - 同一分钟一起坏的：本来互不相干的 TogetherMinPlaces 处以上，真的坏起的时刻相差不超过 TogetherWindowSeconds，源头还不知道
//   - 共同的入口：从外面进来都要经过的组件坏了，同一时刻 EntryGroupMinEntries 个以上的入口打不开，代表是那个组件
const (
	TogetherWindowSeconds = 2 * 60
	TogetherMinPlaces     = 3
	EntryGroupMinEntries  = 2
)
