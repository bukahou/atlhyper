// types_slo.go SLO 目标与路由映射。

package database

import "time"

// ==================== SLO 模型定义 ====================

// SLOTarget SLO 目标配置
type SLOTarget struct {
	ID           int64
	ClusterID    string
	Host         string
	IngressName  string
	IngressClass string
	Namespace    string
	TLS          bool
	// WindowDays SLO 的滚动窗口天数。一个 SLO = 一个固定窗口 + 一组目标，
	// 与用户在页面上选的查看范围无关（那只影响图表画多长）。
	// 默认 7 —— 对齐 ClickHouse 的 7 天 TTL，再长的窗口没有数据支撑。
	WindowDays         int
	AvailabilityTarget float64
	P95LatencyTarget   int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// SLORouteMapping IngressRoute 到域名/路径的映射
// Agent 采集 Traefik IngressRoute CRD 后上报，用于将 service 维度的指标转换为 domain/path 维度
type SLORouteMapping struct {
	ID          int64
	ClusterID   string
	Domain      string
	PathPrefix  string
	IngressName string
	Namespace   string
	TLS         bool
	ServiceKey  string // Traefik service 标识，如 namespace-service-port@kubernetes
	ServiceName string
	ServicePort int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
