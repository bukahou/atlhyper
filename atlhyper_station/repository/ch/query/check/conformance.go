package check

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/apm"
)

// conformance.go 接入体检的自查：时间窗里每个服务（命名空间，服务名，环境）报了哪些属性名、指标名。
//
// 三条查询（链路、日志、指标各一条），只在 10 分钟一次的自查里跑，不进每轮快照的查询。
// 段属性、日志属性只读 Map 的键子列（.keys），⛔ 不读值；资源属性要读值（服务的命名空间、环境是它的值，
// 按服务分组离不开，与服务清单查询同一种读法），顺带比一次版本与镜像标签，并取认代码来源要的四样值
// （vcs 仓库地址与提交、版本、容器名，每样最多 ConformanceValuesLimit 个不同的）。

const (
	// conformanceKindRowLimit 链路查询的行数上限：服务数上限 × 段的种类
	conformanceKindRowLimit = apm.ConformanceServicesLimit * 5
	// conformanceLogRowLimit 日志查询的行数上限：每个服务最多几行（命名空间、环境不同的同名服务各一行）
	conformanceLogRowLimit = apm.ConformanceServicesLimit * 4
	// conformanceMetricRowLimit 指标查询的行数上限
	conformanceMetricRowLimit = apm.ConformanceServicesLimit * apm.ConformanceKeysLimit
)

// conformanceMetricTables 指标的三张表与各自代表的类型
var conformanceMetricTables = []struct{ table, typ string }{
	{"otel_metrics_sum", apm.MetricTypeSum},
	{"otel_metrics_gauge", apm.MetricTypeGauge},
	{"otel_metrics_histogram", apm.MetricTypeHistogram},
}

type conformanceRepository struct{ client sdk.ClickHouseClient }

// NewConformanceRepository 接入体检的自查查询
func NewConformanceRepository(client sdk.ClickHouseClient) repository.ConformanceRepository {
	return &conformanceRepository{client: client}
}

type conformanceKey struct{ namespace, name, env string }

// conformanceKindRow 链路查询的一行
type conformanceKindRow struct {
	key                           conformanceKey
	kind                          string
	spans, errs, exc, ver, verImg uint64
	resKeys, spanKeys             []string
	// 认代码来源要的资源属性值（各最多 ConformanceValuesLimit 个）
	vcsRepos, vcsRevs, versions, containers []string
}

// CheckConformance 见 repository.ConformanceRepository
func (r *conformanceRepository) CheckConformance(ctx context.Context, from, to time.Time, service string) ([]apm.ServiceConformance, error) {
	kinds, err := r.traceRows(ctx, from, to, service)
	if err != nil {
		return nil, err
	}
	out := assembleConformance(kinds)
	if len(out) == 0 {
		return out, nil
	}
	names := conformanceServiceNames(out)
	byKey := make(map[conformanceKey]*apm.ServiceConformance, len(out))
	for i := range out {
		byKey[conformanceKey{out[i].Namespace, out[i].Name, out[i].Environment}] = &out[i]
	}
	// 日志与指标查不到时只记下来：这两样按「没有」判会误报成缺，所以整次自查算失败，等下一次
	if err := r.attachLogs(ctx, from, to, names, byKey); err != nil {
		return nil, err
	}
	if err := r.attachMetrics(ctx, from, to, names, byKey); err != nil {
		return nil, err
	}
	return r.attachMetered(ctx, from, to, byKey, out), nil
}

func (r *conformanceRepository) traceRows(ctx context.Context, from, to time.Time, service string) ([]conformanceKindRow, error) {
	skips := sqlpart.NewScanSkips("conformanceTraces")
	defer skips.Report()
	args := []any{from, to}
	if service != "" {
		args = append(args, service)
	}
	rows, err := r.client.Query(ctx, conformanceTraceQuery(service != ""), args...)
	if err != nil {
		return nil, fmt.Errorf("体检查链路: %w", err)
	}
	defer rows.Close()
	var out []conformanceKindRow
	for rows.Next() {
		var row conformanceKindRow
		if err := rows.Scan(&row.key.name, &row.key.namespace, &row.key.env, &row.kind, &row.spans, &row.errs, &row.exc,
			&row.ver, &row.verImg, &row.resKeys, &row.spanKeys, &row.vcsRepos, &row.vcsRevs, &row.versions, &row.containers); err != nil {
			skips.Add(err)
			continue
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *conformanceRepository) attachLogs(ctx context.Context, from, to time.Time, names []string, byKey map[conformanceKey]*apm.ServiceConformance) error {
	skips := sqlpart.NewScanSkips("conformanceLogs")
	defer skips.Report()
	rows, err := r.client.Query(ctx, conformanceLogQuery(len(names)), conformanceArgs(from, to, names, 1)...)
	if err != nil {
		return fmt.Errorf("体检查日志: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k conformanceKey
		var logs, withTrace, withException uint64
		if err := rows.Scan(&k.name, &k.namespace, &k.env, &logs, &withTrace, &withException); err != nil {
			skips.Add(err)
			continue
		}
		if s := byKey[k]; s != nil {
			s.Logs, s.LogsWithTrace, s.LogExceptions = int64(logs), int64(withTrace), int64(withException)
		}
	}
	return rows.Err()
}

func (r *conformanceRepository) attachMetrics(ctx context.Context, from, to time.Time, names []string, byKey map[conformanceKey]*apm.ServiceConformance) error {
	skips := sqlpart.NewScanSkips("conformanceMetrics")
	defer skips.Report()
	rows, err := r.client.Query(ctx, conformanceMetricQuery(len(names)), conformanceArgs(from, to, names, len(conformanceMetricTables))...)
	if err != nil {
		return fmt.Errorf("体检查指标: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var k conformanceKey
		var m apm.ConformanceMetric
		if err := rows.Scan(&k.name, &k.namespace, &k.env, &m.Name, &m.Type); err != nil {
			skips.Add(err)
			continue
		}
		if s := byKey[k]; s != nil {
			s.Metrics = append(s.Metrics, m)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, s := range byKey {
		if len(s.Metrics) >= apm.ConformanceKeysLimit {
			s.Truncated = true
		}
	}
	return nil
}

// conformanceArgs 每一段子查询的参数：时间范围与服务名（times 段各一份）
func conformanceArgs(from, to time.Time, names []string, times int) []any {
	args := make([]any, 0, times*(2+len(names)))
	for i := 0; i < times; i++ {
		args = append(args, from, to)
		for _, n := range names {
			args = append(args, n)
		}
	}
	return args
}

// conformanceServiceNames 结果里出现的服务名（去重、排序）
func conformanceServiceNames(services []apm.ServiceConformance) []string {
	seen := map[string]bool{}
	var names []string
	for _, s := range services {
		if !seen[s.Name] {
			seen[s.Name] = true
			names = append(names, s.Name)
		}
	}
	sort.Strings(names)
	return names
}

// assembleConformance 把链路查询的各行（一个服务每种段一行）合成每个服务一份：资源属性的键取并集，
// 各数相加；按命名空间、服务名、环境排序，最多 ConformanceServicesLimit 个
func assembleConformance(rows []conformanceKindRow) []apm.ServiceConformance {
	byKey := map[conformanceKey]*apm.ServiceConformance{}
	resKeys := map[conformanceKey]map[string]bool{}
	values := map[conformanceKey]*conformanceValues{}
	var order []conformanceKey
	for _, row := range rows {
		s := byKey[row.key]
		if s == nil {
			if len(order) >= apm.ConformanceServicesLimit {
				continue
			}
			s = &apm.ServiceConformance{Namespace: row.key.namespace, Name: row.key.name, Environment: row.key.env}
			byKey[row.key] = s
			resKeys[row.key] = map[string]bool{}
			values[row.key] = &conformanceValues{}
			order = append(order, row.key)
		}
		values[row.key].add(row)
		s.ErrorSpans += int64(row.errs)
		s.ExceptionEvents += int64(row.exc)
		s.VersionSpans += int64(row.ver)
		s.VersionFromImage += int64(row.verImg)
		for _, k := range row.resKeys {
			resKeys[row.key][k] = true
		}
		keys := sortedUnique(row.spanKeys)
		if len(row.spanKeys) >= apm.ConformanceKeysLimit || len(row.resKeys) >= apm.ConformanceKeysLimit {
			s.Truncated = true
		}
		s.SpanKinds = append(s.SpanKinds, apm.ConformanceSpanKind{Kind: row.kind, Spans: int64(row.spans), Keys: keys})
	}
	out := make([]apm.ServiceConformance, 0, len(order))
	for _, k := range order {
		s := byKey[k]
		s.ResourceKeys = sortedKeys(resKeys[k], apm.ConformanceKeysLimit)
		if len(resKeys[k]) > apm.ConformanceKeysLimit {
			s.Truncated = true
		}
		sort.Slice(s.SpanKinds, func(i, j int) bool { return s.SpanKinds[i].Kind < s.SpanKinds[j].Kind })
		values[k].fill(s)
		s.Metrics = []apm.ConformanceMetric{}
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Environment < out[j].Environment
	})
	return out
}

// conformanceValues 一个服务各种段的行里取到的资源属性值（并集）
type conformanceValues struct{ repos, revs, versions, containers map[string]bool }

func (v *conformanceValues) add(row conformanceKindRow) {
	put := func(set *map[string]bool, in []string) {
		for _, x := range in {
			if x == "" {
				continue
			}
			if *set == nil {
				*set = map[string]bool{}
			}
			(*set)[x] = true
		}
	}
	put(&v.repos, row.vcsRepos)
	put(&v.revs, row.vcsRevs)
	put(&v.versions, row.versions)
	put(&v.containers, row.containers)
}

// fill 各样值按字面排序、各留 ConformanceValuesLimit 个；没有的为 nil
func (v *conformanceValues) fill(s *apm.ServiceConformance) {
	list := func(set map[string]bool) []string {
		if len(set) == 0 {
			return nil
		}
		return sortedKeys(set, apm.ConformanceValuesLimit)
	}
	s.VCSRepositories, s.VCSRevisions, s.Versions, s.Containers = list(v.repos), list(v.revs), list(v.versions), list(v.containers)
}

func sortedUnique(in []string) []string {
	set := make(map[string]bool, len(in))
	for _, k := range in {
		set[k] = true
	}
	return sortedKeys(set, apm.ConformanceKeysLimit)
}

// sortedKeys 集合里的名字按字母排，最多 limit 个
func sortedKeys(set map[string]bool, limit int) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
