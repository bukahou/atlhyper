package model

import (
	"slices"

	"AtlHyper/model_v3/middleware"
)

// MiddlewareListState 中间件清单是哪一种情形：三种「没有」分得开
type MiddlewareListState string

const (
	// MiddlewareListed 自动采集开着，列出来的就是认得出的全部
	MiddlewareListed MiddlewareListState = "ok"
	// MiddlewareNone 自动采集开着，集群里一个都没有认出来
	MiddlewareNone MiddlewareListState = "none"
	// MiddlewareOff 自动采集关着：只认，不连、不收，列出来的都没有数
	MiddlewareOff MiddlewareListState = "off"
	// MiddlewareNotReported Station 没有报这一项：旧的版本，或刚起来还没有看过一遍
	MiddlewareNotReported MiddlewareListState = "not_reported"
)

// MiddlewareStatusCodes 状态的全部代号，规格里的枚举与它是同一组
func MiddlewareStatusCodes() (codes []string) {
	for _, s := range middlewareStatuses {
		if !slices.Contains(codes, s.Code) {
			codes = append(codes, s.Code)
		}
	}
	return codes
}

// MiddlewareStatusOf 一个代号的状态；不认识的（更新的 Station 多报的一种）当成说不清，⛔ 不当成正常
func MiddlewareStatusOf(code string) ViewStatus {
	if i := slices.IndexFunc(middlewareStatuses, func(s ViewStatus) bool { return s.Code == code }); i >= 0 {
		return middlewareStatuses[i]
	}
	return ViewStatus{ToneUnknown, middleware.StateUnknown}
}

// MiddlewareList 一个集群里认得出的数据库与缓存，有事的在前
type MiddlewareList struct {
	State MiddlewareListState `json:"state"`
	// Insight 页面最上面那句结论（insight.OfMiddleware）
	Insight *Insight `json:"insight"`
	// CheckedAt Station 最近一次看是什么时候；没有报过为 null
	CheckedAt *string            `json:"checkedAt"`
	Systems   []MiddlewareSystem `json:"systems"`
	// Troubled 有事的几套
	Troubled int `json:"troubled"`
	// AddressHidden 应用写的地址是链路里的内容：看的人没有 traces.read 时不给，这里写明
	AddressHidden bool `json:"addressHidden"`
	// UnmatchedKeys 放只读账号的 Secret 里认得出写法、集群里却没有这一套的（命名空间或名字写错了），只有键的前半段；UnrecognizedKeys 认不出是哪一套的有几项
	UnmatchedKeys    []string `json:"unmatchedKeys"`
	UnrecognizedKeys int      `json:"unrecognizedKeys"`
}

// HideAddresses 去掉应用写的地址
func (l *MiddlewareList) HideAddresses() {
	l.AddressHidden = true
	for i := range l.Systems {
		one := &l.Systems[i]
		if one.TracesOnly != nil {
			one.TracesOnly.Address = ""
		}
		for j := range one.Users {
			one.Users[j].Addresses = []string{}
		}
	}
}

// MiddlewareSystem 一套：一个 TiDB 集群、一组主从加哨兵的 Redis、单个的一个
type MiddlewareSystem struct {
	ID        string `json:"id"` // 种类/命名空间/名字
	Kind      string `json:"kind"`
	KindLabel string `json:"kindLabel"` // 种类写给人看的样子：TiDB、Redis；不认识的原样
	Mark      string `json:"mark"`      // 图标里的字，与依赖图的数据库同一个
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Version   string `json:"version"` // 说不出为空串
	// Status 各个实例、整个集群的容量里最要紧的那一种
	Status ViewStatus `json:"status"`
	// Findings 判出来的各样不对，要紧的在前；没有为空
	Findings []MiddlewareFinding `json:"findings"`
	// Users 哪几个服务在用（链路里调用方记的），用得多的在前。UsersKnown 为假：Station 没有报这一项，不等于没有人用
	Users      []MiddlewareUser `json:"users"`
	UsersKnown bool             `json:"usersKnown"`
	Load       *MiddlewareLoad  `json:"load"` // 几个服务合起来；没有人用、不知道谁在用为 null
	// TracesOnly 只从链路里看到的一处：没有它自己的数；认出来的一套为 null
	TracesOnly *MiddlewareTracesOnly `json:"tracesOnly"`
	// Roles 各种角色各几个，照实例的先后
	Roles []MiddlewareRole `json:"roles"`
	// Primaries 现在是主的那几个 Pod；不分主从、没有问到为空
	Primaries  []string             `json:"primaries"`
	LastSeenAt *string              `json:"lastSeenAt"` // 最近一次收到数；十分钟里没有收到过为 null
	Instances  []MiddlewareInstance `json:"instances"`
	Storage    *MiddlewareStorage   `json:"storage"` // 整个集群的容量：TiDB 才有，没有数为 null
	// Gauges 详情最上面的几个仪表；Main 清单上只写一个数时写的那一个，没有它自己的数为 null
	Gauges []MiddlewareGauge `json:"gauges"`
	Main   *MiddlewareGauge  `json:"main"`
	// Incidents 它最近出过的几起事件，还没好的在前
	Incidents []MiddlewareIncident `json:"incidents"`
	// Access 给了只读账号才看得到、账号不对的才有：怎么给
	Access *MiddlewareAccess `json:"access"`
}

// MiddlewareRole 一种角色有几个、其中没有事的几个
type MiddlewareRole struct {
	Role  string `json:"role"`
	Total int    `json:"total"`
	OK    int    `json:"ok"`
}

// MiddlewareInstance 一个实例。没有的读数是 null，⛔ 不是 0；整个没有数时 Status 说得出为什么
type MiddlewareInstance struct {
	Pod         string                 `json:"pod"`
	Role        string                 `json:"role"`
	Version     string                 `json:"version"`
	Status      ViewStatus             `json:"status"`
	LastSeenAt  *string                `json:"lastSeenAt"`
	StartedAt   *string                `json:"startedAt"`
	Memory      *MiddlewareUsage       `json:"memory"`      // 字节
	Connections *MiddlewareUsage       `json:"connections"` // 个
	Disk        *MiddlewareDisk        `json:"disk"`        // TiKV 才有
	Redis       *MiddlewareRedis       `json:"redis"`
	Queries     *MiddlewareQueries     `json:"queries"`
	Database    *MiddlewareDatabase    `json:"database"`
	Replication *MiddlewareReplication `json:"replication"` // 从的才有
}

// MiddlewareUsage 用了多少、上限多少、占几成
type MiddlewareUsage struct {
	Used  float64  `json:"used"`
	Limit *float64 `json:"limit"` // 没有上限、说不出上限为 null
	Pct   *float64 `json:"pct"`   // 没有上限时为 null
}

// MiddlewareDisk TiKV 放数据的那块盘
type MiddlewareDisk struct {
	CapacityBytes  float64 `json:"capacityBytes"`
	AvailableBytes float64 `json:"availableBytes"` // 还能写多少
	OwnBytes       float64 `json:"ownBytes"`       // 它自己的数据占多少
	// Pct 不能再写的占几成：同一块盘上别的东西占着的也算
	Pct *float64 `json:"pct"`
}

// MiddlewareRedis Redis 才有的几样；每秒、每分钟的是最近几分钟的平均
type MiddlewareRedis struct {
	Primary *bool `json:"primary"` // 没有问到为 null
	// EvictionPolicy 内存满了怎么办（maxmemory-policy 的原样）；没有问到为空串
	EvictionPolicy string `json:"evictionPolicy"`
	// Evicts 满了会自己淘汰旧的：这时内存占得满不等于有事。没有设内存上限的不会淘汰
	Evicts              bool     `json:"evicts"`
	CommandsPerSecond   *float64 `json:"commandsPerSecond"`
	HitPct              *float64 `json:"hitPct"` // 这几分钟没有人读过为 null
	EvictedPerMinute    *float64 `json:"evictedPerMinute"`
	RejectedConnections *float64 `json:"rejectedConnections"` // 最近十分钟因为连接满了没有接的
}

// MiddlewareDatabase PostgreSQL、MySQL 才有的几样；每秒、每分钟的是最近几分钟的平均，几个库合起来
type MiddlewareDatabase struct {
	Primary *bool `json:"primary"` // 说不准为 null
	// PostgreSQL 的
	SizeBytes          *float64 `json:"sizeBytes"`
	CommitsPerSecond   *float64 `json:"commitsPerSecond"`
	RollbacksPerSecond *float64 `json:"rollbacksPerSecond"`
	HitPct             *float64 `json:"hitPct"`    // 要的数据在它自己的缓存里的占比；这几分钟没有人读过为 null
	Deadlocks          *float64 `json:"deadlocks"` // 最近十分钟几次
	// MySQL 的
	QueriesPerSecond *float64         `json:"queriesPerSecond"`
	SlowPerMinute    *float64         `json:"slowPerMinute"`
	Buffer           *MiddlewareUsage `json:"buffer"` // 缓冲池，字节；用满是正常的
}

// MiddlewareReplication 一个从与主之间
type MiddlewareReplication struct {
	LinkUp        bool   `json:"linkUp"`
	LagBytes      *int64 `json:"lagBytes"`             // 主没有说到它为 null
	SilentSeconds *int64 `json:"silentSeconds"`        // 断着为 null
	LagSeconds    *int64 `json:"lagSeconds,omitempty"` // PostgreSQL、MySQL 才有
}

// MiddlewareQueries TiDB 的语句，最近几分钟的平均；它自己内部执行的不算
type MiddlewareQueries struct {
	PerSecond *float64               `json:"perSecond"`
	FailedPct *float64               `json:"failedPct"`
	AvgMs     *float64               `json:"avgMs"`
	Errors    []MiddlewareErrorCount `json:"errors"` // 最近十分钟报过的错，多的在前
}

// MiddlewareErrorCount 哪一类错误几次；类别照 TiDB 自己分的（planner、kv、schema）
type MiddlewareErrorCount struct {
	Class string  `json:"class"`
	Count float64 `json:"count"`
}

// MiddlewareStorage 当主的 PD 说的整个 TiDB 集群
type MiddlewareStorage struct {
	Space              MiddlewareUsage `json:"space"` // 字节
	StoresUp           int             `json:"storesUp"`
	StoresDown         int             `json:"storesDown"`
	StoresDisconnected int             `json:"storesDisconnected"`
	StoresUnhealthy    int             `json:"storesUnhealthy"`
	StoresLowSpace     int             `json:"storesLowSpace"`
	RegionsMissingPeer int             `json:"regionsMissingPeer"` // 几块数据少了副本
	RegionsDownPeer    int             `json:"regionsDownPeer"`    // 几块数据有副本坏了
}
