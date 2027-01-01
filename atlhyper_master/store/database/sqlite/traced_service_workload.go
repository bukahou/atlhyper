package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type tracedServiceWorkloadDialect struct{}

func (d *Dialect) TracedServiceWorkload() database.TracedServiceWorkloadDialect {
	return &tracedServiceWorkloadDialect{}
}

const tracedServiceWorkloadCols = `cluster_id, namespace, service, environment, k8s_namespace, deployment, last_seen, confirmed_at`

func (d *tracedServiceWorkloadDialect) SelectAll() (string, []any) {
	return `SELECT ` + tracedServiceWorkloadCols + ` FROM traced_service_workloads`, nil
}

func (d *tracedServiceWorkloadDialect) Upsert(w database.TracedServiceWorkload) (string, []any) {
	return `INSERT INTO traced_service_workloads (` + tracedServiceWorkloadCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, namespace, service, environment) DO UPDATE SET
			k8s_namespace = excluded.k8s_namespace,
			deployment = excluded.deployment,
			last_seen = excluded.last_seen,
			confirmed_at = excluded.confirmed_at`,
		[]any{w.ClusterID, w.Namespace, w.Service, w.Environment, w.K8sNamespace, w.Deployment, portable.UTCStamp(w.LastSeen), portable.UTCStamp(w.ConfirmedAt)}
}

func (d *tracedServiceWorkloadDialect) Delete(k database.TracedServiceWorkloadKey) (string, []any) {
	return `DELETE FROM traced_service_workloads WHERE cluster_id = ? AND namespace = ? AND service = ? AND environment = ?`,
		[]any{k.ClusterID, k.Namespace, k.Service, k.Environment}
}

func (d *tracedServiceWorkloadDialect) DeleteConfirmedBefore(before time.Time) (string, []any) {
	return `DELETE FROM traced_service_workloads WHERE confirmed_at < ?`, []any{portable.UTCStamp(before)}
}

func (d *tracedServiceWorkloadDialect) ScanRow(row interface{ Scan(...any) error }) (database.TracedServiceWorkload, error) {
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

const knownServiceEnvCols = `cluster_id, namespace, service, k8s_namespace, environment, last_seen`

func (d *tracedServiceWorkloadDialect) SelectKnownEnvs() (string, []any) {
	return `SELECT ` + knownServiceEnvCols + ` FROM known_service_envs`, nil
}

func (d *tracedServiceWorkloadDialect) UpsertKnownEnv(k database.KnownServiceEnv) (string, []any) {
	return `INSERT INTO known_service_envs (` + knownServiceEnvCols + `) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, namespace, service, k8s_namespace) DO UPDATE SET
			environment = excluded.environment,
			last_seen = excluded.last_seen`,
		[]any{k.ClusterID, k.Namespace, k.Service, k.K8sNamespace, k.Environment, portable.UTCStamp(k.LastSeen)}
}

func (d *tracedServiceWorkloadDialect) DeleteKnownEnvsSeenBefore(before time.Time) (string, []any) {
	return `DELETE FROM known_service_envs WHERE last_seen < ?`, []any{portable.UTCStamp(before)}
}

func (d *tracedServiceWorkloadDialect) ScanKnownEnv(row interface{ Scan(...any) error }) (database.KnownServiceEnv, error) {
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

var _ database.TracedServiceWorkloadDialect = (*tracedServiceWorkloadDialect)(nil)
