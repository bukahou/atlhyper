package repository

import (
	"context"
	"time"

	"AtlHyper/model_v3/middleware"
)

// MiddlewareRepository 采集器收来的中间件指标
type MiddlewareRepository interface {
	// RecentSamples 最近几分钟里每个 Pod 的每条序列；没有收到过的 Pod 不在里面
	RecentSamples(ctx context.Context) (map[middleware.PodRef][]middleware.Sample, error)
	// UsualEvicted 过去 middleware.UsualDays 天里每个 Redis 平时每分钟淘汰多少；没有收到过的 Pod 不在里面
	UsualEvicted(ctx context.Context) (map[middleware.PodRef]middleware.Usual, error)
	// RecentCalls 最近 middleware.CallWindow 里各服务连了哪几处数据库、缓存，调用多的在前
	RecentCalls(ctx context.Context) ([]middleware.Call, error)
}

// MiddlewareHistoryRepository 一套数据库、缓存的曲线
type MiddlewareHistoryRepository interface {
	// MiddlewareHistory 这几个 Pod 从 from 到 to 的各条曲线，照 Pod、曲线的先后；一格多宽与节点的曲线一样
	MiddlewareHistory(ctx context.Context, namespace string, pods []string, from, to time.Time) ([]middleware.Curve, error)
}

// RedisInfoRepository 直接问一个 Redis 或哨兵：没有数时说得出为什么，另有几样官方接收器不给的（淘汰策略、主从断没断）
type RedisInfoRepository interface {
	// AskRedis address 是 主机:端口；连不上、要密码也是一种回答，写在 State 里。account 是用户给的账号，没有给是 nil
	AskRedis(ctx context.Context, address string, account *middleware.Account) middleware.RedisAnswer
}

// DatabaseStatusRepository 用用户给的只读账号问一个 PostgreSQL 或 MySQL：登不上时说得出为什么，另有几样官方接收器不给的
type DatabaseStatusRepository interface {
	// AskDatabase address 是 主机:端口；连不上、账号不对也是一种回答，写在 State 里
	AskDatabase(ctx context.Context, address string, account middleware.Account) middleware.DatabaseAnswer
}
