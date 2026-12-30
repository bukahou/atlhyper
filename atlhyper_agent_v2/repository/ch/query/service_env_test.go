package query

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"

	"AtlHyper/model_v3/apm"
)

// 命名空间的取法：service.namespace，其次 k8s.namespace.name；都没有时为空串（不再记成 default，主控另用占位）
func TestServiceNamespaceExpr_Unchanged(t *testing.T) {
	want := "if(ResourceAttributes['service.namespace'] != '', ResourceAttributes['service.namespace'], ResourceAttributes['k8s.namespace.name'])"
	if got := serviceNamespaceExpr(""); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if got := serviceNamespaceExpr("t1"); !strings.Contains(got, "t1.ResourceAttributes['service.namespace']") {
		t.Errorf("表别名：%s", got)
	}
}

// 同名、不同命名空间或不同环境的是两个服务：两处连线的查询都按完整的身份判断
func TestBetweenServices_FullIdentity(t *testing.T) {
	cond := betweenServices("t1", "t2")
	for _, must := range []string{"t1.ServiceName != t2.ServiceName", serviceNamespaceExpr("t1") + " != " + serviceNamespaceExpr("t2"), envExpr("t1") + " != " + envExpr("t2")} {
		if !strings.Contains(cond, must) {
			t.Errorf("没有比 %s", must)
		}
	}
	if q := edgeSeriesServiceQuery(60, []string{"1"}, []string{"1"}); !strings.Contains(q, "WHERE "+cond+" AND") {
		t.Errorf("曲线的查询没有用它：%s", q)
	}
}

func TestResourceAttrExprs(t *testing.T) {
	if got, want := envExpr(""), "if(ResourceAttributes['deployment.environment.name'] != '', ResourceAttributes['deployment.environment.name'], ResourceAttributes['deployment.environment'])"; got != want {
		t.Errorf("环境：先新后旧\n got %s\nwant %s", got, want)
	}
	if got, want := instanceExpr(), "if(ResourceAttributes['k8s.pod.name'] != '', ResourceAttributes['k8s.pod.name'], ResourceAttributes['service.instance.id'])"; got != want {
		t.Errorf("实例：Pod 名，没有时 service.instance.id\n got %s\nwant %s", got, want)
	}
	wl := workloadRefExpr()
	for _, s := range []string{"'k8s.deployment.name'", "'k8s.statefulset.name'", "'k8s.daemonset.name'", "'Deployment/'", "'StatefulSet/'", "'DaemonSet/'"} {
		if !strings.Contains(wl, s) {
			t.Errorf("工作负载缺 %s：%s", s, wl)
		}
	}
	if strings.Index(wl, "k8s.deployment.name") > strings.Index(wl, "k8s.statefulset.name") {
		t.Errorf("Deployment 先认：%s", wl)
	}
}

// 按服务筛：不给范围时与改之前一样只按服务名；给了命名空间与环境时各加一个条件
func TestServiceCond(t *testing.T) {
	conds, args := serviceCond("checkout", apm.ServiceScope{})
	if len(conds) != 1 || conds[0] != "ServiceName = ?" || len(args) != 1 {
		t.Errorf("不给范围：%v %v", conds, args)
	}
	dev := "dev"
	conds, args = serviceCond("checkout", apm.ServiceScope{Namespace: "shop", Env: &dev})
	if len(conds) != 3 || !strings.Contains(conds[1], "'service.namespace'") || !strings.Contains(conds[2], "'deployment.environment.name'") {
		t.Errorf("命名空间与环境：%v", conds)
	}
	if len(args) != 3 || args[1] != "shop" || args[2] != "dev" {
		t.Errorf("参数：%v", args)
	}
	none := ""
	if _, args = serviceCond("checkout", apm.ServiceScope{Env: &none}); len(args) != 2 || args[1] != "" {
		t.Errorf("未标环境按空串筛：%v", args)
	}
}

// 服务清单、接口统计、曲线按（服务名，命名空间，环境）分；HTTP / 数据库 / 链路列表可按命名空间与环境筛
func TestQueries_GroupByServiceNamespaceEnv(t *testing.T) {
	conds, _ := traceTimeCondition("Timestamp", 15*time.Minute, "", "")
	where := "SpanKind = 'Server' AND " + conds[0]
	cases := map[string]struct {
		q    string
		must []string
	}{
		"服务清单": {listServicesQuery(900, where), []string{"GROUP BY ServiceName, ns, env", "AS k8sNs", "AS workloadRef", "AS pod", "'deployment.environment'"}},
		"接口统计": {listOperationsQuery(900, where), []string{"GROUP BY ServiceName, ns, env, operation", "'deployment.environment.name'"}},
		"清单曲线": {servicesSeriesQuery(30, conds), []string{"GROUP BY ServiceName, ns, env, bucket"}},
	}
	for name, c := range cases {
		for _, m := range c.must {
			if !strings.Contains(c.q, m) {
				t.Errorf("%s 缺 %q：\n%s", name, m, c.q)
			}
		}
	}
}

// 两个命名空间（或两个环境）里同名的服务：HTTP / 数据库 / 链路列表 / 服务曲线按范围筛（改之前只按服务名，合在一起）
func TestServiceScopedQueries_FilterByNamespaceAndEnv(t *testing.T) {
	ctx := context.Background()
	dev := "dev"
	scope := apm.ServiceScope{Namespace: "shop", Env: &dev}
	calls := map[string]func(r *traceRepository){
		"链路列表": func(r *traceRepository) {
			_, _ = r.ListTraces(ctx, "checkout", scope, "", 0, 50, time.Hour, "", "", "", "", "")
		},
		"HTTP": func(r *traceRepository) { _, _ = r.GetHTTPStats(ctx, "checkout", scope, time.Hour, "", "") },
		"数据库":  func(r *traceRepository) { _, _ = r.GetDBStats(ctx, "checkout", scope, time.Hour, "", "") },
		"服务曲线": func(r *traceRepository) { _, _ = r.GetServiceTimeSeries(ctx, "checkout", scope, time.Hour, "", "", 0) },
	}
	for name, call := range calls {
		c := &argCapture{sqlCapture: newSQLCapture(t)}
		call(&traceRepository{client: c})
		if len(c.queries) != 1 {
			t.Fatalf("%s：查询条数 %d", name, len(c.queries))
		}
		q, args := c.queries[0], c.args[0]
		if !strings.Contains(q, "ServiceName = ?") || !strings.Contains(q, serviceNamespaceExpr("")+" = ?") || !strings.Contains(q, envExpr("")+" = ?") {
			t.Errorf("%s 没按命名空间与环境筛：\n%s", name, q)
		}
		if !containsArgs(args, "checkout", "shop", "dev") {
			t.Errorf("%s 参数：%v", name, args)
		}
		assertTimeAndLimit(t, name, q)
	}
	// 阳性对照：不给范围时与改之前一样（只按服务名）
	c := &argCapture{sqlCapture: newSQLCapture(t)}
	_, _ = (&traceRepository{client: c}).GetHTTPStats(ctx, "checkout", apm.ServiceScope{}, time.Hour, "", "")
	if strings.Contains(c.queries[0], "'deployment.environment.name'") || strings.Contains(c.queries[0], "'service.namespace'") {
		t.Errorf("不给范围时不该按命名空间或环境筛：\n%s", c.queries[0])
	}
}

// 相关性分析：给了范围时每一条查询都按命名空间与环境筛；不给时与改之前一样只按服务名
func TestCorrelations_FilterByNamespaceAndEnv(t *testing.T) {
	ctx := context.Background()
	dev := "dev"
	for _, mode := range []string{apm.CorrelationModeFailure, apm.CorrelationModeLatency} {
		c := newSQLCapture(t)
		_, _ = (&traceRepository{client: c}).GetTraceCorrelations(ctx, "checkout", apm.ServiceScope{Namespace: "shop", Env: &dev}, "", mode, time.Hour, "", "")
		if len(c.queries) == 0 {
			t.Fatalf("%s：没有查询", mode)
		}
		for _, q := range c.queries {
			if !strings.Contains(q, serviceNamespaceExpr("")+" = ?") || !strings.Contains(q, envExpr("")+" = ?") || !strings.Contains(q, "Timestamp >= ") {
				t.Errorf("%s 没按命名空间、环境与时间筛：\n%s", mode, q)
			}
		}
	}
	c := newSQLCapture(t)
	_, _ = (&traceRepository{client: c}).GetTraceCorrelations(ctx, "checkout", apm.ServiceScope{}, "", apm.CorrelationModeFailure, time.Hour, "", "")
	if len(c.queries) == 0 || strings.Contains(c.queries[0], "'deployment.environment.name'") || strings.Contains(c.queries[0], "'service.namespace'") {
		t.Errorf("不给范围时不该按命名空间或环境筛：%v", c.queries)
	}
}

// 改过的每一条查询都带时间范围与 LIMIT（dev / prod 共用 ClickHouse）
func TestChangedQueries_HaveTimeRangeAndLimit(t *testing.T) {
	conds, _ := traceTimeCondition("Timestamp", 15*time.Minute, "", "")
	where := "SpanKind = 'Server' AND " + conds[0]
	for name, q := range map[string]string{
		"服务清单":    listServicesQuery(900, where),
		"接口统计":    listOperationsQuery(900, where),
		"清单曲线":    servicesSeriesQuery(30, conds),
		"HTTP":    httpStatsQuery(where),
		"数据库":     dbStatsQuery(where),
		"服务与工作负载": serviceWorkloadsQuery(conds[0]),
	} {
		assertTimeAndLimit(t, name, q)
	}
}

func assertTimeAndLimit(t *testing.T, name, q string) {
	t.Helper()
	if !regexp.MustCompile(`\bTimestamp\s*(>=|>)\s*(\?|now\(\))`).MatchString(q) {
		t.Errorf("%s 没带时间范围：\n%s", name, q)
	}
	if !regexp.MustCompile(`\bLIMIT\s+(\d+|\?)`).MatchString(q) {
		t.Errorf("%s 没带 LIMIT：\n%s", name, q)
	}
}

// 服务清单一行的读取：环境、K8s 命名空间、工作负载（种类与名字）、Pod；旧数据（没报环境、只标 Deployment）读出来与现在一样
func TestListServices_ReadsEnvAndK8sPlacement(t *testing.T) {
	db := sqliteDB(t)
	mustExec(t, db, `CREATE TABLE svc(name TEXT, ns TEXT, env TEXT, workload TEXT, k8sNs TEXT, ref TEXT, pod TEXT, spans INTEGER, errs INTEGER, sr REAL, avgMs REAL, p50 REAL, p95 REAL, p99 REAL, estimated REAL, rps REAL, latest DATETIME, slow DATETIME)`)
	mustExec(t, db, `INSERT INTO svc VALUES
		('checkout', 'shop', 'dev', 'checkout', 'shop-dev', 'Deployment/checkout', 'checkout-1', 10, 1, 0.9, 5, 1, 2, 3, 100, 0.5, '2026-12-01 03:00:00', '2026-12-01 02:59:00'),
		('checkout', 'shop', 'prod', '', 'shop-prod', 'StatefulSet/checkout', 'checkout-0', 20, 0, 1, 5, 1, 2, 3, 20, 1, '2026-12-01 03:00:00', '1970-01-01 00:00:00'),
		('gateway', 'shop-b', '', 'gateway', 'shop-b', 'Deployment/gateway', 'gateway-1', 5, 0, 1, 5, 1, 2, 3, 5, 0.1, '2026-12-01 03:00:00', '1970-01-01 00:00:00')`)
	q := listServicesQuery(traceTimeSec(apm.SnapshotWindow, "", ""), "SpanKind = "+apm.SQLSpanKindServer+" AND Timestamp >= now() - INTERVAL 900 SECOND")
	client := &cannedClient{db: db, canned: map[string]string{q: `SELECT name, ns, env, workload, k8sNs, ref, pod, spans, errs, sr, avgMs, p50, p95, p99, estimated, rps, latest, slow FROM svc`}}
	rows, err := (&traceRepository{client: client}).ListServices(context.Background(), apm.SnapshotWindow, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("三行（同一个服务两个环境各一行）：%+v", rows)
	}
	dev, prod, old := rows[0], rows[1], rows[2]
	if dev.Ref() != (apm.ServiceRef{Namespace: "shop", Name: "checkout", Environment: "dev"}) || prod.Environment != "prod" {
		t.Errorf("环境：%+v %+v", dev.Ref(), prod.Ref())
	}
	if dev.K8sNamespace != "shop-dev" || dev.WorkloadKind != "Deployment" || dev.WorkloadName != "checkout" || dev.Pod != "checkout-1" || dev.Workload != "checkout" {
		t.Errorf("K8s 落点：%+v", dev)
	}
	if prod.WorkloadKind != "StatefulSet" || prod.Workload != "" {
		t.Errorf("StatefulSet 不进 Workload（它只记 Deployment）：%+v", prod)
	}
	if old.Environment != "" || old.Workload != "gateway" || old.Namespace != "shop-b" {
		t.Errorf("没报环境的服务：环境为空串，其余与现在一样：%+v", old)
	}
	// 只送来一成链路的：收到的个数原样，另带一个抵几个；全送的不带
	if dev.SpanCount != 10 || dev.Weight != 10 || dev.EstimatedRequests() != 100 || dev.EstimatedErrors() != 10 || prod.Weight != 0 {
		t.Errorf("收到 %d 个、一个抵 %v 个；全送的一个抵 %v 个", dev.SpanCount, dev.Weight, prod.Weight)
	}
	if want := time.Date(2026, 12, 1, 2, 59, 0, 0, time.UTC).UnixNano(); dev.LatestSlowUnixNano != want || prod.LatestSlowUnixNano != 0 {
		t.Errorf("最近一个慢请求的时间 %d（应为 %d），窗口里没有慢请求的 %d（应为 0）", dev.LatestSlowUnixNano, want, prod.LatestSlowUnixNano)
	}
}

// 最近一个慢请求的时间：慢的界线取自主控判 P99 过线的那个常量，与其余几列在同一条汇总里
func TestListServices_SlowLineIsTheP99Line(t *testing.T) {
	q := listServicesQuery(900, "SpanKind = 'x'")
	if want := fmt.Sprintf("maxIf(Timestamp, Duration > %d) AS latestSlow", int64(apm.HighP99LatencyMs)*1_000_000); !strings.Contains(q, want) {
		t.Errorf("没有 %q：\n%s", want, q)
	}
	if n := strings.Count(q, "SELECT"); n != 1 {
		t.Errorf("一条汇总里有 %d 个 SELECT，应只扫一遍", n)
	}
}

// 约定名守门：链路、运行时、日志、大模型、相关性这几类查询的源码里 ⛔ 不写属性名的字面量（只经对照表取），
// 生成的 SQL 里出现的资源属性名都在 apm.ResourceAttrs() 里
func TestAPMQueries_AttributeNamesOnlyFromConventionTables(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	inScope := regexp.MustCompile(`^(trace.*|runtime.*|log.*|genai|correlation|helpers|operation)\.go$`)
	lit := regexp.MustCompile(`(ResourceAttributes|SpanAttributes)\[\s*'[A-Za-z]|(resAttrs|spanAttrs)\[\s*"[A-Za-z]`)
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || !inScope.MatchString(f) {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for i, line := range strings.Split(string(b), "\n") {
			if lit.MatchString(line) {
				t.Errorf("%s:%d 另写了属性名：%s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
	if checked < 10 || !lit.MatchString(`SELECT ResourceAttributes['k8s.pod.name']`) || !lit.MatchString(`resAttrs["service.version"]`) {
		t.Fatalf("装置没起作用（查了 %d 个文件）", checked)
	}

	known := map[string]bool{}
	for _, a := range apm.ResourceAttrs() {
		for _, n := range a.Names() {
			known[n] = true
		}
	}
	c := newSQLCapture(t)
	r := &traceRepository{client: c}
	ctx := context.Background()
	dev := "dev"
	_, _ = r.ListServices(ctx, time.Hour, "", "")
	_, _ = r.ListOperations(ctx, time.Hour, "", "")
	_, _ = r.ListServicesTimeSeries(ctx, time.Hour, "", "")
	_, _ = r.GetServiceTimeSeries(ctx, "checkout", apm.ServiceScope{Namespace: "shop", Env: &dev}, time.Hour, "", "", 0)
	_, _ = r.GetTopology(ctx, time.Hour, "", "")
	_, _ = r.GetTraceCorrelations(ctx, "checkout", apm.ServiceScope{Namespace: "shop", Env: &dev}, "", apm.CorrelationModeFailure, time.Hour, "", "")
	_, _ = r.ListServiceWorkloads(ctx, time.Hour)
	rt := &runtimeRepository{client: c}
	_, _ = rt.LatestRuntimeByService(ctx)
	_, _ = rt.GetRuntime(ctx, "checkout", "shop", &dev, time.Hour, "", "")
	res := regexp.MustCompile(`ResourceAttributes\['([^']+)'\]`)
	seen := map[string]bool{}
	for _, q := range c.queries {
		for _, m := range res.FindAllStringSubmatch(q, -1) {
			seen[m[1]] = true
			if !known[m[1]] {
				t.Errorf("查询里的资源属性 %q 不在对照表里：\n%s", m[1], q)
			}
		}
	}
	for _, want := range []string{"deployment.environment.name", "deployment.environment", "service.instance.id", "k8s.statefulset.name"} {
		if !seen[want] {
			t.Errorf("阳性对照：没有一条查询读到 %s", want)
		}
	}
}

// argCapture 记下查询文本与参数
type argCapture struct {
	*sqlCapture
	args [][]any
}

func (c *argCapture) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	c.args = append(c.args, args)
	return c.sqlCapture.Query(ctx, q, args...)
}

func containsArgs(args []any, want ...any) bool {
	i := 0
	for _, a := range args {
		if i < len(want) && a == want[i] {
			i++
		}
	}
	return i == len(want)
}

// 快照那一条服务统计：每一分钟自己的数与合计在同一条汇总里（只扫一遍、照样有时间范围与上限），页面现查的那一条不带
func TestServicesByMinute_SameQuerySameScan(t *testing.T) {
	c := newSQLCapture(t)
	_, _ = (&traceRepository{client: c}).ListServicesByMinute(context.Background(), apm.SnapshotWindow)
	if len(c.queries) != 1 {
		t.Fatalf("应只查一条：%d 条", len(c.queries))
	}
	q := c.queries[0]
	assertTimeAndLimit(t, "快照的服务统计", q)
	if n := strings.Count(q, "SELECT"); n != 1 || strings.Contains(q, "GROUP BY ServiceName, ns, env,") {
		t.Errorf("应只扫一遍、还是一个服务一行：\n%s", q)
	}
	for _, want := range []string{"AS minutes", "AS minuteErrors", "AS minuteNs", "AS minuteBuckets", "AS minuteCounts", serverFailureCond() + ")], [toUInt64(Duration)]", "ORDER BY startsWith(ns, '_outside'), spanCount DESC"} {
		if !strings.Contains(q, want) {
			t.Errorf("缺 %q：\n%s", want, q)
		}
	}
	if plain := listServicesQuery(900, "SpanKind = 'x'"); strings.Contains(plain, "minutes") {
		t.Errorf("页面现查的那一条不该带每分钟的数：\n%s", plain)
	}
}

// 读出来的每分钟的数落在各自的服务上；请求最多的 MaxMinuteServices 个之外的只有合计
func TestReadServices_Minutes(t *testing.T) {
	at := int64(1_767_000_000 / 60)
	rows := &serviceRows{n: apm.MaxMinuteServices + 1, minutes: []any{
		[]uint64{uint64(at), uint64(at + 1)}, []uint64{0, 2}, []uint64{3_000_000, 90_000_000},
		[]uint64{apm.MinuteLatencyKey(at*60, 1_000_000), apm.MinuteLatencyKey(at*60+60, 30_000_000)}, []uint64{3, 3}}}
	list, err := (&traceRepository{client: rows}).ListServicesByMinute(context.Background(), apm.SnapshotWindow)
	if err != nil || len(list) != rows.n {
		t.Fatalf("%d 行 %v", len(list), err)
	}
	m := list[0].Minutes
	if len(m) != 2 || m[0].Start != at*60 || m[0].Count != 3 || m[0].Errors != 0 || m[1].Count != 3 || m[1].Errors != 2 || m[1].SumNs != 90_000_000 {
		t.Errorf("每分钟的数：%+v", m)
	}
	if last := list[rows.n-1]; last.Minutes != nil || last.SpanCount != 7 {
		t.Errorf("第 %d 个应只有合计：%+v", rows.n, last)
	}
}

// serviceRows 查服务统计的假结果：n 行都一样
type serviceRows struct {
	sdk.ClickHouseClient
	n, at   int
	minutes []any
}

func (r *serviceRows) Query(context.Context, string, ...any) (sdk.Rows, error) { return r, nil }
func (r *serviceRows) Next() bool                                              { r.at++; return r.at <= r.n }
func (r *serviceRows) Close() error                                            { return nil }
func (r *serviceRows) Err() error                                              { return nil }
func (r *serviceRows) Scan(dest ...any) error {
	*dest[0].(*string), *dest[7].(*int64) = "checkout", 7
	for i, v := range r.minutes {
		*dest[19+i].(*[]uint64) = v.([]uint64)
	}
	return nil
}

// 在哪台机器上只认外面的服务的：集群里的应用也写 host.name，写的是节点或 Pod
func TestListServices_MachinesOnlyOfOutsideServices(t *testing.T) {
	q := listServicesQuery(900, "1")
	want := `arraySort(groupUniqArrayIf(32)(ResourceAttributes['host.name'], startsWith(` + serviceNamespaceExpr("") + `, '_outside'))) AS machines`
	if !strings.Contains(q, want) {
		t.Errorf("没有 %s：\n%s", want, q)
	}
}
