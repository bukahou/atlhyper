// SLO Dialect 里写法通用的语句（目标配置 + 路由映射）
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type SLODialect struct{}

// ==================== Targets ====================

func (d *SLODialect) SelectTargets(clusterID string) (string, []any) {
	return `SELECT id, cluster_id, host, ingress_name, ingress_class, namespace, tls, window_days, availability_target, p95_latency_target, created_at, updated_at
		FROM slo_targets WHERE cluster_id = ? ORDER BY host`, []any{clusterID}
}

func (d *SLODialect) ScanTarget(rows *sql.Rows) (*database.SLOTarget, error) {
	t := &database.SLOTarget{}
	var tls int
	var createdAt, updatedAt string
	err := rows.Scan(&t.ID, &t.ClusterID, &t.Host, &t.IngressName, &t.IngressClass,
		&t.Namespace, &tls, &t.WindowDays, &t.AvailabilityTarget, &t.P95LatencyTarget,
		&createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	t.TLS = tls == 1
	t.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	t.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return t, nil
}

func (d *SLODialect) SelectRouteMappingByServiceKey(clusterID, serviceKey string) (string, []any) {
	return `SELECT id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at
		FROM slo_route_mapping WHERE cluster_id = ? AND service_key = ?`,
		[]any{clusterID, serviceKey}
}

func (d *SLODialect) SelectRouteMappingsByDomain(clusterID, domain string) (string, []any) {
	return `SELECT id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at
		FROM slo_route_mapping WHERE cluster_id = ? AND domain = ? ORDER BY path_prefix, service_key`,
		[]any{clusterID, domain}
}

func (d *SLODialect) SelectAllRouteMappings(clusterID string) (string, []any) {
	return `SELECT id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at
		FROM slo_route_mapping WHERE cluster_id = ? ORDER BY domain, path_prefix, service_key`,
		[]any{clusterID}
}

func (d *SLODialect) SelectAllDomains(clusterID string) (string, []any) {
	return `SELECT DISTINCT domain FROM slo_route_mapping WHERE cluster_id = ? ORDER BY domain`,
		[]any{clusterID}
}

func (d *SLODialect) DeleteRouteMapping(clusterID, domain, pathPrefix, serviceKey string) (string, []any) {
	return `DELETE FROM slo_route_mapping WHERE cluster_id = ? AND domain = ? AND path_prefix = ? AND service_key = ?`,
		[]any{clusterID, domain, pathPrefix, serviceKey}
}

func (d *SLODialect) ScanRouteMapping(rows *sql.Rows) (*database.SLORouteMapping, error) {
	m := &database.SLORouteMapping{}
	var tls int
	var createdAt, updatedAt string
	err := rows.Scan(&m.ID, &m.ClusterID, &m.Domain, &m.PathPrefix, &m.IngressName,
		&m.Namespace, &tls, &m.ServiceKey, &m.ServiceName, &m.ServicePort,
		&createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.TLS = tls == 1
	m.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	m.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return m, nil
}
