package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// maxLogSources 一次最多几个工作负载
const maxLogSources = 500

type storedDataRepository struct{ client sdk.ClickHouseClient }

// NewStoredDataRepository 库里的数据从哪来、占多少
func NewStoredDataRepository(client sdk.ClickHouseClient) repository.StoredDataRepository {
	return &storedDataRepository{client: client}
}

// logSourcesQuery 最近收到容器日志的工作负载，与它们自己用 OpenTelemetry 发来的条数。认不出工作负载的按 Pod 名
func logSourcesQuery(window time.Duration) string {
	pod := resourceAttrExpr("", apm.ResAttrK8sPod)
	return fmt.Sprintf(`
		SELECT %s AS ns, if(%s != '', %s, %s) AS source,
		       toInt64(countIf(%s)) AS fromContainer, toInt64(countIf(NOT (%s))) AS fromApp
		FROM otel_logs
		WHERE Timestamp >= now() - INTERVAL %d SECOND AND %s != ''
		GROUP BY ns, source
		HAVING fromContainer > 0
		ORDER BY fromContainer DESC
		LIMIT %d`, k8sNamespaceExpr(""), workloadRefExpr(), workloadRefExpr(), pod, logOfContainer, logOfContainer, int64(window/time.Second), pod, maxLogSources)
}

func (r *storedDataRepository) LogSources(ctx context.Context, window time.Duration) ([]cluster.LogSource, error) {
	rows, err := r.client.Query(ctx, logSourcesQuery(window))
	if err != nil {
		return nil, fmt.Errorf("查日志从哪来: %w", err)
	}
	defer rows.Close()
	out := []cluster.LogSource{}
	for rows.Next() {
		var s cluster.LogSource
		if err := rows.Scan(&s.Namespace, &s.Workload, &s.Container, &s.App); err != nil {
			return nil, fmt.Errorf("读日志从哪来: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// storeUsageQuery 只读系统表里的元数据；子查询的结果可以为空，不换成 0 就读不进来。最近一整天写进多少按昨天的分区算：各表按天分区
var storeUsageQuery = strings.TrimSpace(`
		SELECT toInt64(ifNull((SELECT sum(bytes_on_disk) FROM system.parts WHERE active AND database = currentDatabase()), 0)) AS used,
		       toInt64(ifNull((SELECT sum(bytes_on_disk) FROM system.parts WHERE active AND database = currentDatabase() AND toDate(min_time) = yesterday()), 0)) AS day,
		       toInt64(ifNull((SELECT sum(free_space) FROM system.disks), 0)) AS free,
		       toInt64(ifNull((SELECT sum(total_space) FROM system.disks), 0)) AS total`)

func (r *storedDataRepository) StoreUsage(ctx context.Context) (*cluster.StoreUsage, error) {
	var u cluster.StoreUsage
	if err := r.client.QueryRow(ctx, storeUsageQuery).Scan(&u.UsedBytes, &u.DayBytes, &u.FreeBytes, &u.TotalBytes); err != nil {
		return nil, fmt.Errorf("查库占了多少: %w", err)
	}
	return &u, nil
}
