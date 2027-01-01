package trace

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/apm"
)

// maxServiceWorkloads 一次最多读多少个服务，远多于正常集群
const maxServiceWorkloads = 10000

// NewServiceWorkloadRepository 链路服务（命名空间，服务名，环境）→ Deployment 的对应（与链路查询同一个客户端）
func NewServiceWorkloadRepository(client sdk.ClickHouseClient) repository.ServiceWorkloadRepository {
	return &traceRepository{client: client}
}

// serviceWorkloadsQuery 服务端的段里每个服务（命名空间 + 服务名 + 环境）最近一次标的 Deployment、它所在的 K8s 命名空间
// 与最近一次见到的时刻（同名服务在两个环境里各一行，各对到自己 K8s 命名空间里的 Deployment）
func serviceWorkloadsQuery(timeWhere string) string {
	return fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, %s AS env,
		       argMax(%s, Timestamp) AS k8sNs,
		       argMax(%s, Timestamp) AS workload,
		       max(Timestamp) AS last
		FROM otel_traces
		WHERE SpanKind = %s AND %s AND %s != ''
		GROUP BY ServiceName, ns, env
		LIMIT %d`, sqlpart.ServiceNamespaceExpr(""), sqlpart.EnvExpr(""), sqlpart.K8sNamespaceExpr(""), sqlpart.ResourceAttrExpr("", apm.ResAttrK8sDeployment), apm.SQLSpanKindServer, timeWhere,
		sqlpart.ResourceAttrExpr("", apm.ResAttrK8sDeployment), maxServiceWorkloads)
}

// ListServiceWorkloads 见 repository.ServiceWorkloadRepository
func (r *traceRepository) ListServiceWorkloads(ctx context.Context, since time.Duration) ([]apm.ServiceWorkload, error) {
	conds, args := TraceTimeCondition("Timestamp", since, "", "")
	if len(conds) != 1 {
		return nil, fmt.Errorf("服务与 Deployment 的对应：时间条件不对（%d 条）", len(conds))
	}
	rows, err := r.client.Query(ctx, serviceWorkloadsQuery(conds[0]), args...)
	if err != nil {
		return nil, fmt.Errorf("查服务与 Deployment 的对应: %w", err)
	}
	defer rows.Close()
	var out []apm.ServiceWorkload
	for rows.Next() {
		var w apm.ServiceWorkload
		if err := rows.Scan(&w.Service, &w.Namespace, &w.Environment, &w.K8sNamespace, &w.Workload, &w.LastSeen); err != nil {
			return nil, fmt.Errorf("读服务与 Deployment 的对应: %w", err)
		}
		w.LastSeen = w.LastSeen.UTC()
		out = append(out, w)
	}
	return apm.WithoutForwarded(out), rows.Err()
}
