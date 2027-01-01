package model

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/model_v3/middleware"
)

// 主控判出来的状态。其余的状态代号就是 Station 报的（model_v3/middleware 的 State*）
const (
	MiddlewareStatusLinkDown            = "link_down"            // 与主之间断了
	MiddlewareStatusStoresDown          = "stores_down"          // PD 说有存储节点没了
	MiddlewareStatusMemoryFull          = "memory_full"          // 不会淘汰，内存快到上限
	MiddlewareStatusConnectionsFull     = "connections_full"     // 连接快到上限
	MiddlewareStatusConnectionsRejected = "connections_rejected" // 连接满了，拒绝过
	MiddlewareStatusLagging             = "lagging"              // Redis 从的落后主的很多
	MiddlewareStatusBehind              = "behind"               // PostgreSQL、MySQL 从的落后主的很久；只在页面上说，不提醒
	MiddlewareStatusAccountStopped      = "account_stopped"      // 原来收得到，现在它不认给的只读账号了
	MiddlewareStatusEvicting            = "evicting"             // 淘汰得比平时多很多
	MiddlewareStatusStoresDisconnected  = "stores_disconnected"  // PD 有一会儿没有收到存储节点的心跳
	MiddlewareStatusLowSpace            = "low_space"            // PD 说有存储节点空间低
	MiddlewareStatusReplicasMissing     = "replicas_missing"     // 有数据少了副本
	MiddlewareStatusOnlyInTraces        = "only_in_traces"       // 只从链路里看到，没有它自己的数
)

// 多少算有事。页面、先后、提醒、AI 用的都是这一处
const (
	MiddlewareFullWarnPct = 80.0
	MiddlewareFullCritPct = 95.0
	// MiddlewareLagBytes 与 MiddlewareSilentSeconds 照 Redis 自己的默认值定：主给一个从攒着没发出去的到 64 MiB、持续一分钟，主会断开它
	// （client-output-buffer-limit replica）；主每 10 秒说一次话、60 秒没有声音算断（repl-ping-replica-period、repl-timeout），30 秒是连着错过三次
	MiddlewareLagBytes      = 64 << 20
	MiddlewareSilentSeconds = middleware.SilentSeconds
	// MiddlewareBehindFor PostgreSQL、MySQL 的从落后到了 middleware.BehindSeconds、连着这么多秒才算：一笔大的写进来会冒一下
	MiddlewareBehindFor = 600
	// MiddlewareEvictTimes 每分钟淘汰的到平时最忙的那些小时的几倍才算多很多；少于 MiddlewareEvictMinPerMinute 个的不算；
	// 看过的不到 MiddlewareEvictMinHours 个小时时没有「平时」，不判
	MiddlewareEvictTimes        = 3.0
	MiddlewareEvictMinPerMinute = 100.0
	MiddlewareEvictMinHours     = 24
	// MiddlewareTellAfter 一样不对连着这么久才提醒：滚动更新时主从会断几十秒，连接数会一下子上去。MiddlewareBackAfter 没有了满这么久才算好，数在线上来回时不反复说
	MiddlewareTellAfter = 5 * time.Minute
	MiddlewareBackAfter = 10 * time.Minute
)

// middlewareStatuses 从要紧到不要紧，一套的状态取最前面的那一种。
// 没有数不等于坏了：要密码、要账号、没有收到数的不标颜色。原来连得上、现在连不上的标黄；从来没有连上过的不标——多半是网络策略不让 Station 连，应用照样在用
var middlewareStatuses = []ViewStatus{
	{ToneCrit, middleware.StateNotRunning},
	{ToneCrit, MiddlewareStatusLinkDown},
	{ToneCrit, MiddlewareStatusStoresDown},
	{ToneCrit, MiddlewareStatusMemoryFull},
	{ToneCrit, MiddlewareStatusConnectionsFull},
	{ToneWarn, middleware.StateUnreachable},
	{ToneWarn, MiddlewareStatusStoresDisconnected},
	{ToneWarn, MiddlewareStatusMemoryFull},
	{ToneWarn, MiddlewareStatusConnectionsRejected},
	{ToneWarn, MiddlewareStatusConnectionsFull},
	{ToneWarn, MiddlewareStatusLagging},
	{ToneWarn, MiddlewareStatusBehind},
	{ToneWarn, MiddlewareStatusAccountStopped},
	{ToneWarn, MiddlewareStatusLowSpace},
	{ToneWarn, MiddlewareStatusReplicasMissing},
	{ToneWarn, MiddlewareStatusEvicting},
	{ToneUnknown, middleware.StateUnreachable},
	{ToneUnknown, middleware.StateNoData},
	{ToneUnknown, middleware.StateRefused},
	{ToneUnknown, middleware.StateAccountRejected},
	{ToneUnknown, middleware.StateAccountInvalid},
	{ToneUnknown, middleware.StateNeedsRestart},
	{ToneUnknown, middleware.StateAccountPending},
	{ToneUnknown, middleware.StateNeedsPassword},
	{ToneUnknown, middleware.StateNeedsAccount},
	{ToneUnknown, middleware.StateNoPort},
	{ToneUnknown, middleware.StateNotCollected},
	{ToneUnknown, middleware.StateUnknown},
	{ToneUnknown, MiddlewareStatusOnlyInTraces},
	{ToneOK, middleware.StateOK},
}

// MiddlewareWarnsToo 这一样有没有黄的一档（内存、连接先黄后红；断了的只有红）
func MiddlewareWarnsToo(code string) bool {
	return slices.Contains(middlewareStatuses, ViewStatus{ToneWarn, code})
}

// CompareMiddlewareStatus 要紧的在前；不认识的排在最后
func CompareMiddlewareStatus(a, b ViewStatus) int {
	rank := func(s ViewStatus) int {
		if i := slices.Index(middlewareStatuses, s); i >= 0 {
			return i
		}
		return len(middlewareStatuses)
	}
	return cmp.Compare(rank(a), rank(b))
}

// WorstMiddlewareStatus 几个里最要紧的那一种；一个都没有时说不清
func WorstMiddlewareStatus(list ...ViewStatus) ViewStatus {
	if len(list) == 0 {
		return MiddlewareStatusOf(middleware.StateUnknown)
	}
	return slices.MinFunc(list, CompareMiddlewareStatus)
}

// MiddlewareFinding 判出来的一样不对。数照各种代号：
//
//	memory_full、connections_full  value 用了多少，limit 上限，pct 占几成
//	connections_rejected           value 最近十分钟拒绝了几个
//	lagging                        value 落后多少字节，seconds 多少秒没有收到主的话
//	behind                         seconds 落后多少秒
//	evicting                       value 每分钟淘汰几个，limit 平时最忙的那些小时每分钟几个
//	stores_*、low_space            value 几个存储节点
//	replicas_missing               value 几块数据
type MiddlewareFinding struct {
	Code string `json:"code"`
	Tone Tone   `json:"tone"`
	// Pod 哪一个实例；说的是整套的为空串
	Pod     string   `json:"pod"`
	Value   *float64 `json:"value"`
	Limit   *float64 `json:"limit"`
	Pct     *float64 `json:"pct"`
	Seconds *int64   `json:"seconds"`
}

// MiddlewareUser 一个服务用着这一套；数是调用方看到的，最近 15 分钟的
type MiddlewareUser struct {
	Namespace   string   `json:"namespace"`
	Service     string   `json:"service"`
	Environment string   `json:"environment"`
	PerSecond   float64  `json:"perSecond"`
	ErrorPct    float64  `json:"errorPct"`
	AvgMs       float64  `json:"avgMs"`
	P95Ms       float64  `json:"p95Ms"`
	Databases   []string `json:"databases"` // 用到的库名，应用没有写为空
	Addresses   []string `json:"addresses"` // 它写的地址；没有 traces.read 的为空
}

// MiddlewareTracesOnly 只从链路里看到的一处
type MiddlewareTracesOnly struct {
	// Why 为什么没有它自己的数：middlewareusers 的 Why*
	Why     string `json:"why"`
	Address string `json:"address"` // 应用写的地址；没有写、没有 traces.read 的为空串
	// Candidates 一个地址对上了不止一套时是哪几套
	Candidates []MiddlewareRef `json:"candidates"`
}

// MiddlewareRef 说的是哪一套
type MiddlewareRef struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	KindLabel string `json:"kindLabel"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}
