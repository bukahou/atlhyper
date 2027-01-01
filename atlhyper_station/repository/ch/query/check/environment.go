package check

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	ingressquery "AtlHyper/atlhyper_station/repository/ch/query/ingress"
	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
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
	pod := sqlpart.ResourceAttrExpr("", apm.ResAttrK8sPod)
	return fmt.Sprintf(`
		SELECT %s AS ns, if(%s != '', %s, %s) AS source,
		       toInt64(countIf(%s)) AS fromContainer, toInt64(countIf(NOT (%s))) AS fromApp
		FROM otel_logs
		WHERE Timestamp >= now() - INTERVAL %d SECOND AND %s != ''
		GROUP BY ns, source
		HAVING fromContainer > 0
		ORDER BY fromContainer DESC
		LIMIT %d`, sqlpart.K8sNamespaceExpr(""), sqlpart.WorkloadRefExpr(), sqlpart.WorkloadRefExpr(), pod, logquery.LogOfContainer, logquery.LogOfContainer, int64(window/time.Second), pod, maxLogSources)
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

// ingressStillThere 一个实例多久没有抓过就不算还在：换了 Pod 之后，原来那个的最后一次留在库里
const ingressStillThere = 2 * time.Minute

// ingressScrapesQuery 各种入口找到了几个实例、现在抓不抓得到，与有几个后端的请求数。up 是抓取自己附带的：抓到为 1，抓不到为 0
func ingressScrapesQuery(window time.Duration) string {
	jobs := "'" + strings.Join([]string{metricnames.IngressJobNginx, metricnames.IngressJobTraefik, metricnames.IngressJobCilium}, "', '") + "'"
	return fmt.Sprintf(`
		SELECT job, toInt64(countIf(up = 1)) AS reached, toInt64(countIf(up != 1)) AS failed, toInt64(max(backends)) AS backends
		FROM (
		    SELECT ServiceName AS job, ResourceAttributes['%[1]s'] AS inst, argMax(Value, TimeUnix) AS up
		    FROM otel_metrics_gauge
		    WHERE ServiceName IN (%[2]s) AND MetricName = 'up' AND TimeUnix >= now() - INTERVAL %[3]d SECOND
		    GROUP BY job, inst
		) AS instances
		LEFT JOIN (
		    SELECT ServiceName AS job, uniqExact(Attributes['%[4]s'], Attributes['%[5]s']) AS backends
		    FROM otel_metrics_sum
		    WHERE ServiceName IN (%[2]s) AND MetricName = '%[6]s' AND TimeUnix >= now() - INTERVAL %[7]d SECOND
		    GROUP BY job
		) AS requests USING (job)
		GROUP BY job
		ORDER BY job`, ingressquery.LabelInstance, jobs, int64(ingressStillThere/time.Second), ingressquery.LabelNamespace, ingressquery.LabelService, metricnames.MetricIngressRequests, int64(window/time.Second))
}

func (r *storedDataRepository) IngressScrapes(ctx context.Context, window time.Duration) ([]cluster.IngressScrape, error) {
	rows, err := r.client.Query(ctx, ingressScrapesQuery(window))
	if err != nil {
		return nil, fmt.Errorf("查入口抓得怎么样: %w", err)
	}
	defer rows.Close()
	out := []cluster.IngressScrape{}
	for rows.Next() {
		var s cluster.IngressScrape
		if err := rows.Scan(&s.Kind, &s.Reached, &s.Failed, &s.Backends); err != nil {
			return nil, fmt.Errorf("读入口抓得怎么样: %w", err)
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
