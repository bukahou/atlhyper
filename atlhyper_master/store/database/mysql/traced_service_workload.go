package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type tracedServiceWorkloadDialect struct {
	portable.TracedServiceWorkloadDialect
}

func (d *Dialect) TracedServiceWorkload() database.TracedServiceWorkloadDialect {
	return &tracedServiceWorkloadDialect{}
}

func (d *tracedServiceWorkloadDialect) Upsert(w database.TracedServiceWorkload) (string, []any) {
	return `INSERT INTO traced_service_workloads (` + portable.TracedServiceWorkloadCols + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			k8s_namespace = VALUES(k8s_namespace),
			deployment = VALUES(deployment),
			last_seen = VALUES(last_seen),
			confirmed_at = VALUES(confirmed_at)`,
		[]any{w.ClusterID, w.Namespace, w.Service, w.Environment, w.K8sNamespace, w.Deployment, portable.UTCStamp(w.LastSeen), portable.UTCStamp(w.ConfirmedAt)}
}

func (d *tracedServiceWorkloadDialect) UpsertKnownEnv(k database.KnownServiceEnv) (string, []any) {
	return `INSERT INTO known_service_envs (` + portable.KnownServiceEnvCols + `) VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			environment = VALUES(environment),
			last_seen = VALUES(last_seen)`,
		[]any{k.ClusterID, k.Namespace, k.Service, k.K8sNamespace, k.Environment, portable.UTCStamp(k.LastSeen)}
}

var _ database.TracedServiceWorkloadDialect = (*tracedServiceWorkloadDialect)(nil)
