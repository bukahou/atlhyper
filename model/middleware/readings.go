package middleware

import "time"

// JobName 采集器给收来的中间件指标写的 service.name；查询按它找
const JobName = "middleware"

// PodRef 一个 Pod
type PodRef struct{ Namespace, Name string }

// Sample 一个 Pod 的一条序列在最近几分钟里的样子
type Sample struct {
	Metric string
	Label  string // 分成几条的按哪一项分（type、result）；不分的为空
	Last   float64
	At     time.Time // 最后一个点的时刻
	// Grown 累计值这段时间涨了多少（重启过的从 0 接着算），Over 是头尾两个点隔多久；只有一个点时都是 0
	Grown float64
	Over  time.Duration
}

// RedisAnswer 向一个 Redis 或哨兵要 INFO，它答的
type RedisAnswer struct {
	// State 答了是 StateOK；连不上、要密码、不给看各是 State* 里的那一种，后面的都没有
	State          string
	Version        string
	Primary        bool
	EvictionPolicy string
	// MaxClients 最多接几个连接；Redis 7 起才说，没有说是 0
	MaxClients int64
	// Follows 从的跟着哪个主，哨兵看着哪几个主：它们自己写的 主机:端口，主机可能是地址也可能是名字
	Follows []string
	// 从的才有：与主之间断没断、多少秒没有收到主的话
	LinkUp        bool
	SilentSeconds *int64
	// 主的才有：写到哪了，每个从（主机:端口）跟到哪了
	Offset   int64
	Replicas map[string]int64
}

// DatabaseAnswer 用只读账号登录一个 PostgreSQL、MySQL，它答的
type DatabaseAnswer struct {
	// State 答了是 StateOK；登不上、不给看各是 State* 里的那一种，后面的都没有
	State   string
	Version string
	// Primary 说不准时没有：账号没有看复制的权限
	Primary        *bool
	MaxConnections int64
	BufferBytes    int64 // MySQL 的缓冲池多大。不用接收器报的：同一项 MySQL 报字节、MariaDB 报的是页数
	StartedAt      *time.Time
	Replication    *Replication // 从的才有
}
