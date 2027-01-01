// Package middleware 集群里的中间件（数据库、缓存）：认得出的有哪几套，每一套几个实例、现在怎样，没有数的是为什么。
package middleware

import (
	"slices"
	"time"
)

// 认得出的几种
const (
	KindTiDB       = "tidb"
	KindRedis      = "redis"
	KindPostgreSQL = "postgresql"
	KindMySQL      = "mysql"
)

// kindLabels 各种的写法，三种语言都一样
var kindLabels = map[string]string{KindTiDB: "TiDB", KindRedis: "Redis", KindPostgreSQL: "PostgreSQL", KindMySQL: "MySQL"}

// KindLabel 一种怎么写给人看；不认识的原样
func KindLabel(kind string) string {
	if label, ok := kindLabels[kind]; ok {
		return label
	}
	return kind
}

// SilentSeconds 从的这么久没有收到主的话算落后：主每 10 秒说一次话、60 秒没有声音算断，30 秒是连着错过三次
const SilentSeconds = 30

// BehindSeconds PostgreSQL、MySQL 的从放到的那一笔早于主上这么多秒，算落后得多；一笔大的写进来会冒一下，连着多久另记（Replication.BehindFor）
const BehindSeconds = 60

// 实例的角色
const (
	RoleTiDB       = "tidb"
	RolePD         = "pd"
	RoleTiKV       = "tikv"
	RoleRedis      = "redis"
	RoleSentinel   = "sentinel"
	RolePostgreSQL = "postgresql"
	RoleMySQL      = "mysql"
)

// 一个实例现在怎样。除了 StateOK 都说明为什么没有数，⛔ 不合成一种、不把没有写成 0。
const (
	StateOK              = "ok"               // 有最近几分钟的数
	StateNoData          = "no_data"          // 在跑、没有说连不上，但最近几分钟一个数都没有收到
	StateUnreachable     = "unreachable"      // 连不上
	StateNeedsPassword   = "needs_password"   // 连得上，要密码
	StateRefused         = "refused"          // 连得上，不给看：受保护模式、账号没有权限、那个端口要 TLS
	StateNeedsAccount    = "needs_account"    // 要给一个只读账号才采得到（PostgreSQL、MySQL）
	StateFull            = "connections_full" // 连接满了，连看一眼的都不接
	StateNotRunning      = "not_running"      // Pod 没有在跑
	StateAccountRejected = "account_rejected" // 给了账号，对方说用户名或密码不对
	StateAccountInvalid  = "account_invalid"  // 给的账号写得不全、不能用，哪里不对见 Instance.AccountProblem
	StateNeedsRestart    = "needs_restart"    // 账号是 Station 起来之后才放好、改过的，重启一次才用得上（采集器不会自己重读的旧写法，见 AccountPlace.Reloads）
	StateAccountPending  = "account_pending"  // 账号刚放好、改过，登录得上，采集器正要去收第一次
	StateNoPort          = "no_port"          // 容器没有声明端口，不知道往哪连
	StateNotCollected    = "not_collected"    // 自动采集关着
	StateUnknown         = "unknown"          // 这一次没查成：存监控数据的库查不了
)

// statesByWeight 从要紧到不要紧
var statesByWeight = []string{StateUnreachable, StateFull, StateNotRunning, StateNoData, StateRefused, StateAccountRejected, StateAccountInvalid, StateNeedsRestart, StateAccountPending, StateNeedsPassword, StateNeedsAccount, StateNoPort, StateNotCollected, StateUnknown, StateOK}

// States 全部的状态，从要紧到不要紧
func States() []string { return slices.Clone(statesByWeight) }

// WorstState 几个实例里最要紧的那一种；一个都没有时是空的
func WorstState(instances []Instance) string {
	for _, state := range statesByWeight {
		if slices.ContainsFunc(instances, func(i Instance) bool { return i.State == state }) {
			return state
		}
	}
	return ""
}

// Report 一个集群里认出来的中间件
type Report struct {
	// CheckedAt 最近一次看是什么时候
	CheckedAt time.Time `json:"checkedAt"`
	// Collecting 自动采集开没开。关着时照样认，但一个都不连、不收，Systems 是空的也不等于在看
	Collecting bool     `json:"collecting"`
	Systems    []System `json:"systems"`
	// Accounts 只读账号放在哪；清单里没有挂那个 Secret 的（换过程序、没有换清单）没有
	Accounts *AccountPlace `json:"accounts,omitempty"`
	// Calls 各服务连了哪几处数据库、缓存（链路里调用一侧记下的）；CallsAt 是什么时候查的，没有查成、没有接存监控数据的库时没有
	Calls   []Call     `json:"calls,omitempty"`
	CallsAt *time.Time `json:"callsAt,omitempty"`
}

// AccountPlace 用户把只读账号放在哪，与放了、却没有对上哪一套的。⛔ 只有键的前半段，没有用户名与密码
type AccountPlace struct {
	Namespace string `json:"namespace"`
	Secret    string `json:"secret"`
	// Workload Station 归哪个 StatefulSet：账号放好之后要重启它
	Workload string `json:"workload"`
	// Reloads 采集器自己会重读账号，不用重启。以前的 Station 与以前的清单没有这一项
	Reloads bool `json:"reloads,omitempty"`
	// Unmatched 认得出是哪一套的写法、集群里却没有这一套：命名空间或名字写错了
	Unmatched []string `json:"unmatched,omitempty"`
	// Unrecognized 有几项的键认不出是哪一套
	Unrecognized int `json:"unrecognized,omitempty"`
}

// System 一套：一个 TiDB 集群、一组主从加哨兵的 Redis、单个的一个
type System struct {
	ID        string `json:"id"` // 种类/命名空间/名字
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	// State 几个实例里最要紧的那一种（State*）
	State string `json:"state"`
	// LastSeenAt 最近一次收到数是什么时候；没有收到过（或早于回看的时间）时没有
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
	Instances  []Instance `json:"instances"`
	// Storage TiDB 才有：PD 说的整个集群的容量与数据是不是都齐；PD 没有数时没有
	Storage *TiDBStorage `json:"storage,omitempty"`
}

// Instance 一个实例。各项读数没有时不带，不写成 0
type Instance struct {
	Pod        string     `json:"pod"`
	Role       string     `json:"role"`
	Version    string     `json:"version,omitempty"`
	State      string     `json:"state"`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	// MariaDB 种类记作 MySQL 的里面，镜像是 MariaDB 的：建账号的语句不一样
	MariaDB bool `json:"mariaDB,omitempty"`
	// MemoryBytes 进程自己说用着多少
	MemoryBytes *float64         `json:"memoryBytes,omitempty"`
	Connections *float64         `json:"connections,omitempty"`
	Redis       *RedisReading    `json:"redis,omitempty"`
	Queries     *QueryReading    `json:"queries,omitempty"`
	Disk        *DiskReading     `json:"disk,omitempty"`
	Database    *DatabaseReading `json:"database,omitempty"`
	// AccountKey 缺账号、账号不对的才有：在 Secret 里那几项的键的前半段；AccountProblem 是写得哪里不对（Account*）
	AccountKey     string `json:"accountKey,omitempty"`
	AccountProblem string `json:"accountProblem,omitempty"`
}

// DatabaseReading PostgreSQL、MySQL 自己说的。每秒、每分钟的都是最近几分钟的平均，几个库合起来
type DatabaseReading struct {
	Primary        *bool    `json:"primary,omitempty"`
	MaxConnections *float64 `json:"maxConnections,omitempty"`
	// PostgreSQL 的
	SizeBytes          *float64 `json:"sizeBytes,omitempty"`
	CommitsPerSecond   *float64 `json:"commitsPerSecond,omitempty"`
	RollbacksPerSecond *float64 `json:"rollbacksPerSecond,omitempty"`
	HitPct             *float64 `json:"hitPct,omitempty"`    // 要的数据在它自己的缓存里的占比；没有人读过时没有
	Deadlocks          *float64 `json:"deadlocks,omitempty"` // 最近几分钟几次
	// MySQL 的
	QueriesPerSecond *float64     `json:"queriesPerSecond,omitempty"`
	SlowPerMinute    *float64     `json:"slowPerMinute,omitempty"`
	BufferBytes      *float64     `json:"bufferBytes,omitempty"` // 缓冲池多大
	BufferUsedBytes  *float64     `json:"bufferUsedBytes,omitempty"`
	Replication      *Replication `json:"replication,omitempty"` // 从的才有
}

// RedisReading Redis 自己说的。每秒、每分钟的都是最近几分钟的平均
type RedisReading struct {
	Primary *bool `json:"primary,omitempty"`
	// EvictionPolicy 内存满了怎么办（maxmemory-policy 的原样）。不是 noeviction 的，满了会自己淘汰，不等于坏事
	EvictionPolicy string `json:"evictionPolicy,omitempty"`
	// MaxMemoryBytes 内存上限，0 = 没有设
	MaxMemoryBytes      *float64 `json:"maxMemoryBytes,omitempty"`
	CommandsPerSecond   *float64 `json:"commandsPerSecond,omitempty"`
	HitPct              *float64 `json:"hitPct,omitempty"` // 这几分钟没有人读过时没有
	EvictedPerMinute    *float64 `json:"evictedPerMinute,omitempty"`
	EvictedUsual        *Usual   `json:"evictedUsual,omitempty"`        // 平时淘汰多少：现在淘汰得不少时才查
	MaxConnections      *float64 `json:"maxConnections,omitempty"`      // 最多接几个连接；旧的版本不说，没有
	RejectedConnections *float64 `json:"rejectedConnections,omitempty"` // 最近几分钟因为连接满了没有接的
	// Replication 从的才有
	Replication *Replication `json:"replication,omitempty"`
}

// Replication 一个从与主之间
type Replication struct {
	LinkUp bool `json:"linkUp"`
	// LagBytes 主写到哪减去它跟到哪，主在同一刻说的；主没有说到它时没有
	LagBytes *int64 `json:"lagBytes,omitempty"`
	// SilentSeconds 多少秒没有收到主的话；断着的时候没有
	SilentSeconds *int64 `json:"silentSeconds,omitempty"`
	// LagSeconds PostgreSQL、MySQL 的：放到的那一笔是主上多少秒以前的
	LagSeconds *int64 `json:"lagSeconds,omitempty"`
	// BehindFor 落后到了 BehindSeconds、已经连着几秒；没有到的没有。Station 重启后从头算
	BehindFor *int64 `json:"behindFor,omitempty"`
}

// QueryReading TiDB 的语句，最近几分钟的平均；它自己内部执行的不算
type QueryReading struct {
	PerSecond       *float64     `json:"perSecond,omitempty"`
	FailedPerSecond *float64     `json:"failedPerSecond,omitempty"`
	AvgMs           *float64     `json:"avgMs,omitempty"`
	Errors          []ErrorCount `json:"errors,omitempty"` // 最近几分钟报过的错，多的在前
}

// ErrorCount 哪一类错误几次。类别照 TiDB 自己分的（planner、kv、schema）
type ErrorCount struct {
	Class string  `json:"class"`
	Count float64 `json:"count"`
}

// DiskReading TiKV 的盘
type DiskReading struct {
	CapacityBytes  float64 `json:"capacityBytes"`
	AvailableBytes float64 `json:"availableBytes"`
	UsedBytes      float64 `json:"usedBytes"`
}

// TiDBStorage 当主的 PD 说的
type TiDBStorage struct {
	CapacityBytes      float64 `json:"capacityBytes"`
	UsedBytes          float64 `json:"usedBytes"`
	StoresUp           int     `json:"storesUp"`
	StoresDown         int     `json:"storesDown"`
	StoresDisconnected int     `json:"storesDisconnected"`
	StoresUnhealthy    int     `json:"storesUnhealthy"`
	StoresLowSpace     int     `json:"storesLowSpace"`
	// 有几块数据少了副本、有几块的副本坏了
	RegionsMissingPeer int `json:"regionsMissingPeer"`
	RegionsDownPeer    int `json:"regionsDownPeer"`
}

// Usual 一样数平时多少：过去 UsualDays 天、不含最近一小时，按小时算
type Usual struct {
	PerMinute float64 `json:"perMinute"` // 忙的那些小时（95 分位）每分钟多少
	Hours     int     `json:"hours"`     // 看过几个小时
}

const (
	// UsualDays 「平时」回看几天
	UsualDays = 7
	// AskUsualFrom 每分钟到这么多才去查平时是多少
	AskUsualFrom = 100
)
