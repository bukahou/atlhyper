package model

// CoGroupWindowSeconds 同一个集群、同一条检测（同一项自带检测，或同一条告警条件）开立的事件，开立时间彼此相隔不超过这么久算「同时发生」；
// 组成之后，从代表那一起开立起这么久之内再开立的同类事件也加入这一组
const CoGroupWindowSeconds = 120

// CoGroupMinIncidents 同时发生的同类事件至少几起才归成一组（只调查一次、通知合成一条）
const CoGroupMinIncidents = 3

// 同一组副本先后出同样的事（风险状态机开的事件）：同一个集群、同一个命名空间、同一种信号且原因相同、同一个容器名，
// 开立时间彼此相隔不超过 ReplicaGroupWindowSeconds 的达到 ReplicaGroupMinIncidents 起归成一组。
// 与入口同时失败那套分开定义：连锁故障（一台接一台被结束）比同一时刻一起失败慢得多
const (
	ReplicaGroupWindowSeconds   = 30 * 60
	ReplicaGroupMinIncidents    = 2
	ReplicaGroupHighAtIncidents = 3 // 组员达到这么多起时，组的严重度至少到「高」
)

// 一组是哪一种（IncidentCoGroup.kind）
const (
	CoGroupKindSimultaneous = "simultaneous" // 同一时刻同一条检测在几个对象上一起触发
	CoGroupKindReplicas     = "replicas"     // 同一组副本先后出同样的事
)
