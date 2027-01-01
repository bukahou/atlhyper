// SQLite SLO Dialect 实现（目标配置 + 路由映射）
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type sloDialect struct{ portable.SLODialect }

func (d *sloDialect) UpsertTarget(t *database.SLOTarget) (string, []any) {
	query := `INSERT INTO slo_targets (cluster_id, host, ingress_name, ingress_class, namespace, tls, window_days, availability_target, p95_latency_target, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET
		ingress_name = excluded.ingress_name,
		ingress_class = excluded.ingress_class,
		namespace = excluded.namespace,
		tls = excluded.tls,
		window_days = excluded.window_days,
		availability_target = excluded.availability_target,
		p95_latency_target = excluded.p95_latency_target,
		updated_at = excluded.updated_at`
	args := []any{
		t.ClusterID, t.Host, t.IngressName, t.IngressClass, t.Namespace,
		portable.BoolToInt(t.TLS), t.WindowDays, t.AvailabilityTarget, t.P95LatencyTarget,
		portable.UTCStamp(t.CreatedAt), portable.UTCStamp(t.UpdatedAt),
	}
	return query, args
}

// ==================== Route Mapping ====================

func (d *sloDialect) UpsertRouteMapping(m *database.SLORouteMapping) (string, []any) {
	query := `INSERT INTO slo_route_mapping (cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, domain, path_prefix, service_key) DO UPDATE SET
		ingress_name = excluded.ingress_name,
		namespace = excluded.namespace,
		tls = excluded.tls,
		service_name = excluded.service_name,
		service_port = excluded.service_port,
		updated_at = excluded.updated_at`
	args := []any{
		m.ClusterID, m.Domain, m.PathPrefix, m.IngressName, m.Namespace,
		portable.BoolToInt(m.TLS), m.ServiceKey, m.ServiceName, m.ServicePort,
		portable.UTCStamp(m.CreatedAt), portable.UTCStamp(m.UpdatedAt),
	}
	return query, args
}

var _ database.SLODialect = (*sloDialect)(nil)
