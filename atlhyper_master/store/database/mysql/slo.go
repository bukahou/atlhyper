// MySQL SLO Dialect 实现（目标配置 + 路由映射）
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type sloDialect struct{ portable.SLODialect }

func (d *sloDialect) UpsertTarget(t *database.SLOTarget) (string, []any) {
	query := `INSERT INTO slo_targets (cluster_id, host, ingress_name, ingress_class, namespace, tls, window_days, availability_target, p95_latency_target, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
		id = LAST_INSERT_ID(id),
		ingress_name = VALUES(ingress_name),
		ingress_class = VALUES(ingress_class),
		namespace = VALUES(namespace),
		tls = VALUES(tls),
		window_days = VALUES(window_days),
		availability_target = VALUES(availability_target),
		p95_latency_target = VALUES(p95_latency_target),
		updated_at = VALUES(updated_at)`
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
		ON DUPLICATE KEY UPDATE
		id = LAST_INSERT_ID(id),
		ingress_name = VALUES(ingress_name),
		namespace = VALUES(namespace),
		tls = VALUES(tls),
		service_name = VALUES(service_name),
		service_port = VALUES(service_port),
		updated_at = VALUES(updated_at)`
	args := []any{
		m.ClusterID, m.Domain, m.PathPrefix, m.IngressName, m.Namespace,
		portable.BoolToInt(m.TLS), m.ServiceKey, m.ServiceName, m.ServicePort,
		portable.UTCStamp(m.CreatedAt), portable.UTCStamp(m.UpdatedAt),
	}
	return query, args
}

var _ database.SLODialect = (*sloDialect)(nil)
