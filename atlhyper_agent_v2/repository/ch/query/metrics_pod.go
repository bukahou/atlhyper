// metrics_pod.go Pod 的资源曲线（kubelet 统计里 Pod 一级的 CPU 与内存）：一个 Pod，或一个工作负载的所有 Pod。
//
// 先取每个 Pod 在每一格里的平均，再在 Pod 之间取平均与最高；dev 与 prod 共用 ClickHouse，
// 查询带起止与 LIMIT，名字一律走参数。
package query

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/metricnames"
	"AtlHyper/model_v3/metrics"
)

// maxPodSeriesRows 结果最多几格（与指令参数的上限一致，多出来截断）
const maxPodSeriesRows = 1500

// Pod 名字里前缀之后的部分：StatefulSet 是序号，ReplicaSet / DaemonSet 是 5 位随机串（K8s 起名规则）
const (
	podSuffixOrdinal = "^[0-9]+$"
	podSuffixRandom  = "^[a-z0-9]{5}$"
)

func podSuffixPattern(o metrics.PodOwner) string {
	if o.Ordinal {
		return podSuffixOrdinal
	}
	return podSuffixRandom
}

type podSeriesRepository struct {
	client sdk.ClickHouseClient
}

// NewPodSeriesQueryRepository 创建 Pod 曲线查询仓库
func NewPodSeriesQueryRepository(client sdk.ClickHouseClient) repository.PodSeriesQueryRepository {
	return &podSeriesRepository{client: client}
}

// podSeriesFilter 一次查询：pod 不为空时取这一个 Pod，否则取 owners 名下的 Pod
type podSeriesFilter struct {
	namespace  string
	pod        string
	owners     []metrics.PodOwner
	metric     string // 统一名
	start, end time.Time
	step       time.Duration
}

const podNameExpr = "ResourceAttributes['" + metricnames.KubeletAttrPod + "']"

// podCondition 只要这一个 Pod，或这几个控制器名下的 Pod
func (f podSeriesFilter) podCondition() (string, []any, error) {
	switch {
	case f.pod != "":
		return podNameExpr + " = ?", []any{f.pod}, nil
	case len(f.owners) > 0:
		parts := make([]string, 0, len(f.owners))
		var args []any
		for _, o := range f.owners {
			prefix := o.Prefix()
			parts = append(parts, "(startsWith("+podNameExpr+", ?) AND match(substring("+podNameExpr+", ?), ?))")
			args = append(args, prefix, len(prefix)+1, podSuffixPattern(o))
		}
		return "(" + strings.Join(parts, " OR ") + ")", args, nil
	}
	return "", nil, errors.New("须给出 Pod 或控制器")
}

// podSeriesQuery SQL 与参数（SQL 里只有常量与占位符）
func podSeriesQuery(f podSeriesFilter) (string, []any, error) {
	name, ok := podMetricNames[f.metric]
	if !ok {
		return "", nil, fmt.Errorf("不认识的 Pod 指标 %q", f.metric)
	}
	stepSec := int(f.step / time.Second)
	if stepSec <= 0 {
		return "", nil, errors.New("格宽须为正")
	}
	podCond, podArgs, err := f.podCondition()
	if err != nil {
		return "", nil, err
	}
	args := append([]any{name, f.namespace, f.start, f.end}, podArgs...)
	q := fmt.Sprintf(`
		SELECT bucket, avg(v) AS avg_v, max(v) AS max_v, toUInt32(count()) AS pods, max(last_at) AS last_at
		FROM (
			SELECT %[1]s AS pod,
			       toStartOfInterval(TimeUnix, INTERVAL %[2]d SECOND) AS bucket,
			       avg(Value) AS v,
			       max(TimeUnix) AS last_at
			FROM otel_metrics_gauge
			WHERE MetricName = ?
			  AND ResourceAttributes['%[3]s'] = ?
			  AND TimeUnix >= ? AND TimeUnix < ?
			  AND %[4]s
			GROUP BY pod, bucket
		)
		GROUP BY bucket
		ORDER BY bucket
		LIMIT %[5]d`, podNameExpr, stepSec, metricnames.KubeletAttrNamespace, podCond, maxPodSeriesRows)
	return q, args, nil
}

type podSeriesRow struct {
	bucket   time.Time
	avg, max float64
	pods     uint32
	lastAt   time.Time
}

func buildPodSeries(metric string, step time.Duration, rows []podSeriesRow) *metrics.PodSeries {
	out := &metrics.PodSeries{Metric: metric, StepSeconds: int(step / time.Second), Points: make([]metrics.PodSeriesPoint, 0, len(rows))}
	var last time.Time
	for _, r := range rows {
		out.Points = append(out.Points, metrics.PodSeriesPoint{At: r.bucket.UTC().Format(time.RFC3339), Avg: r.avg, Max: r.max, Pods: int(r.pods)})
		if r.lastAt.After(last) {
			last = r.lastAt
		}
	}
	if !last.IsZero() {
		out.LastAt = last.UTC().Format(time.RFC3339)
	}
	return out
}

func (r *podSeriesRepository) query(ctx context.Context, f podSeriesFilter) (*metrics.PodSeries, error) {
	q, args, err := podSeriesQuery(f)
	if err != nil {
		return nil, err
	}
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查 Pod 的资源曲线: %w", err)
	}
	defer rows.Close()
	var out []podSeriesRow
	for rows.Next() {
		var row podSeriesRow
		if err := rows.Scan(&row.bucket, &row.avg, &row.max, &row.pods, &row.lastAt); err != nil {
			return nil, fmt.Errorf("读 Pod 的资源曲线: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	series := buildPodSeries(f.metric, f.step, out)
	if f.metric == metrics.PodMetricCPU {
		r.addThrottling(ctx, f, series)
	}
	return series, nil
}

// PodSeries 见 repository.PodSeriesQueryRepository
func (r *podSeriesRepository) PodSeries(ctx context.Context, namespace, pod, metric string, start, end time.Time, step time.Duration) (*metrics.PodSeries, error) {
	return r.query(ctx, podSeriesFilter{namespace: namespace, pod: pod, metric: metric, start: start, end: end, step: step})
}

// WorkloadSeries 见 repository.PodSeriesQueryRepository
func (r *podSeriesRepository) WorkloadSeries(ctx context.Context, namespace string, owners []metrics.PodOwner, metric string, start, end time.Time, step time.Duration) (*metrics.PodSeries, error) {
	return r.query(ctx, podSeriesFilter{namespace: namespace, owners: owners, metric: metric, start: start, end: end, step: step})
}

// podMetricNames Pod 曲线的统一名 → 采集器写的原名
var podMetricNames = map[string]string{
	metrics.PodMetricCPU:    metricnames.KubeletPodCPU,
	metrics.PodMetricMemory: metricnames.KubeletPodMemory,
}
