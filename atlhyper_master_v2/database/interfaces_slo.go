// interfaces_slo.go SLO 目标与路由映射的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
)

// SLORepository SLO 配置与路由映射访问接口
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
type SLORepository interface {
	// Targets
	GetTargets(ctx context.Context, clusterID string) ([]*SLOTarget, error)
	GetTargetsByHost(ctx context.Context, clusterID, host string) ([]*SLOTarget, error)
	UpsertTarget(ctx context.Context, t *SLOTarget) error
	DeleteTarget(ctx context.Context, clusterID, host, timeRange string) error

	// Route Mapping
	UpsertRouteMapping(ctx context.Context, m *SLORouteMapping) error
	GetRouteMappingByServiceKey(ctx context.Context, clusterID, serviceKey string) (*SLORouteMapping, error)
	GetRouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*SLORouteMapping, error)
	GetAllRouteMappings(ctx context.Context, clusterID string) ([]*SLORouteMapping, error)
	GetAllDomains(ctx context.Context, clusterID string) ([]string, error)
	// DeleteRouteMapping 删一条（集群 + 域名 + 路径 + 后端，与表的唯一键相同）
	DeleteRouteMapping(ctx context.Context, clusterID, domain, pathPrefix, serviceKey string) error
}

// SLODialect SLO 配置与路由映射 SQL 方言
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
type SLODialect interface {
	// Targets
	SelectTargets(clusterID string) (query string, args []any)
	SelectTargetsByHost(clusterID, host string) (query string, args []any)
	UpsertTarget(t *SLOTarget) (query string, args []any)
	DeleteTarget(clusterID, host, timeRange string) (query string, args []any)
	ScanTarget(rows *sql.Rows) (*SLOTarget, error)

	// Route Mapping
	UpsertRouteMapping(m *SLORouteMapping) (query string, args []any)
	SelectRouteMappingByServiceKey(clusterID, serviceKey string) (query string, args []any)
	SelectRouteMappingsByDomain(clusterID, domain string) (query string, args []any)
	SelectAllRouteMappings(clusterID string) (query string, args []any)
	SelectAllDomains(clusterID string) (query string, args []any)
	DeleteRouteMapping(clusterID, domain, pathPrefix, serviceKey string) (query string, args []any)
	ScanRouteMapping(rows *sql.Rows) (*SLORouteMapping, error)
}
