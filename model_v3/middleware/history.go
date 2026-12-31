package middleware

import "AtlHyper/model_v3/metrics"

// 历史里的各条曲线。说的是一个实例的带 Pod，说的是整套的不带
const (
	CurveMemory      = "memory"      // 字节
	CurveConnections = "connections" // 个
	CurveCommands    = "commands"    // Redis：每秒几条命令
	CurveHitPct      = "hitPct"      // Redis、PostgreSQL：命中率
	CurveEvicted     = "evicted"     // Redis：每分钟淘汰几个
	CurveQueries     = "queries"     // TiDB、MySQL：每秒几条语句
	CurveAvgMs       = "avgMs"       // TiDB：平均耗时
	CurveFailedPct   = "failedPct"   // TiDB：失败的占比
	CurveStorage     = "storage"     // TiDB 整套：用了多少字节
	CurveCommits     = "commits"     // PostgreSQL：每秒提交几次
	CurveSize        = "size"        // PostgreSQL：各个库加起来多少字节
	CurveBuffer      = "buffer"      // MySQL：缓冲池用了多少字节
)

// Curve 一条曲线。没有数的那几格没有点，不写成 0
type Curve struct {
	Pod    string          `json:"pod,omitempty"`
	Key    string          `json:"key"`
	Points []metrics.Point `json:"points"`
}
