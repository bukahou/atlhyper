package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type TracedServiceWorkloadDialect struct{}

const TracedServiceWorkloadCols = `cluster_id, namespace, service, environment, k8s_namespace, deployment, last_seen, confirmed_at`

func (d *TracedServiceWorkloadDialect) SelectAll() (string, []any) {
	return `SELECT ` + TracedServiceWorkloadCols + ` FROM traced_service_workloads`, nil
}

func (d *TracedServiceWorkloadDialect) Delete(k database.TracedServiceWorkloadKey) (string, []any) {
	return `DELETE FROM traced_service_workloads WHERE cluster_id = ? AND namespace = ? AND service = ? AND environment = ?`,
		[]any{k.ClusterID, k.Namespace, k.Service, k.Environment}
}

func (d *TracedServiceWorkloadDialect) DeleteConfirmedBefore(before time.Time) (string, []any) {
	return `DELETE FROM traced_service_workloads WHERE confirmed_at < ?`, []any{UTCStamp(before)}
}

func (d *TracedServiceWorkloadDialect) ScanRow(row interface{ Scan(...any) error }) (database.TracedServiceWorkload, error) {
	var w database.TracedServiceWorkload
	var lastSeen, confirmedAt string
	if err := row.Scan(&w.ClusterID, &w.Namespace, &w.Service, &w.Environment, &w.K8sNamespace, &w.Deployment, &lastSeen, &confirmedAt); err != nil {
		return w, err
	}
	var err error
	if w.LastSeen, err = time.Parse(time.RFC3339, lastSeen); err != nil {
		return w, fmt.Errorf("服务名对应的 last_seen %q: %w", lastSeen, err)
	}
	if w.ConfirmedAt, err = time.Parse(time.RFC3339, confirmedAt); err != nil {
		return w, fmt.Errorf("服务名对应的 confirmed_at %q: %w", confirmedAt, err)
	}
	return w, nil
}

const KnownServiceEnvCols = `cluster_id, namespace, service, k8s_namespace, environment, last_seen`

func (d *TracedServiceWorkloadDialect) SelectKnownEnvs() (string, []any) {
	return `SELECT ` + KnownServiceEnvCols + ` FROM known_service_envs`, nil
}

func (d *TracedServiceWorkloadDialect) DeleteKnownEnvsSeenBefore(before time.Time) (string, []any) {
	return `DELETE FROM known_service_envs WHERE last_seen < ?`, []any{UTCStamp(before)}
}

func (d *TracedServiceWorkloadDialect) ScanKnownEnv(row interface{ Scan(...any) error }) (database.KnownServiceEnv, error) {
	var k database.KnownServiceEnv
	var lastSeen string
	if err := row.Scan(&k.ClusterID, &k.Namespace, &k.Service, &k.K8sNamespace, &k.Environment, &lastSeen); err != nil {
		return k, err
	}
	var err error
	if k.LastSeen, err = time.Parse(time.RFC3339, lastSeen); err != nil {
		return k, fmt.Errorf("见过的服务环境的 last_seen %q: %w", lastSeen, err)
	}
	return k, nil
}
