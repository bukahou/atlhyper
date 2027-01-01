package trace

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// 调用一侧的聚合：只扫调用一侧的段、带时间条件与行数上限，按（命名空间、服务名）与对端的结构化属性分组，
// 对端的主机与端口新旧名都认（没有 server.address 时取 url.full 里的），失败按服务错误率同一条规则数
func TestTopologyClientQuery_Shape(t *testing.T) {
	conds, _ := TraceTimeCondition("Timestamp", 15*time.Minute, "", "")
	q := topologyClientQuery(conds, false)
	for _, must := range []string{
		"SpanKind = " + apm.SQLSpanKindClient,
		"Timestamp >= now() - INTERVAL 900 SECOND",
		"GROUP BY ServiceName, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort",
		"ORDER BY startsWith(ns, '_outside'), calls DESC",
		sqlpart.EnvExpr(""), sqlpart.K8sNamespaceExpr(""),
		"LIMIT 2001",
		sqlpart.ServiceNamespaceExpr(""),
		ServerFailureCond(),
		"'peer.service'", "'server.address'", "'net.peer.name'", "'server.port'", "'net.peer.port'", "'url.full'", "'http.url'",
		"domain(", "port(",
	} {
		if !strings.Contains(q, must) {
			t.Errorf("缺少 %q：\n%s", must, q)
		}
	}
	if strings.Contains(q, "?") {
		t.Errorf("查询里有字面的 ?（会被当成占位符）：\n%s", q)
	}
}

// 一行一组：数据库调用成数据库节点与边（错误率照旧按标了出错的），其余成调用一侧的边（失败不算调用方的问题）；
// 同名服务在不同命名空间里各是一组；时间占比的分母是调用方自己服务端段的时长之和
func TestFoldClientCalls(t *testing.T) {
	rows := []apm.ClientCallGroup{
		{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "shop", PeerHost: "checkout", PeerPort: "8080"}, Calls: 100, ErrorSpans: 30, Failures: 20, P95Ms: 10004, DurationNs: 4e11},
		{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "pay", PeerHost: "checkout"}, Calls: 10, ErrorSpans: 0, Failures: 0, P95Ms: 12, DurationNs: 1e8},
		{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "shop", DBSystem: "postgresql", DBName: "orders"}, Calls: 50, ErrorSpans: 5, Failures: 5, P95Ms: 3, P99Ms: 9, DurationNs: 1e8},
		{ClientCallKey: apm.ClientCallKey{Service: "worker", Namespace: "jobs", PeerService: "ledger"}, Calls: 0},
	}
	nodeSet := map[string]bool{"shop/gateway": true}
	ownNs := map[string]float64{"shop/gateway": 8e11}
	dbNodes, dbEdges, callers := apm.FoldClientCalls(rows, nodeSet, ownNs, 100)

	want := []apm.CallerEdge{
		{Namespace: "shop", Service: "gateway", PeerHost: "checkout", PeerPort: "8080", Calls: 100, Errors: 20, RPS: 1, P95Ms: 10004, DurationNs: 4e11, TimeSharePct: 50},
		{Namespace: "pay", Service: "gateway", PeerHost: "checkout", Calls: 10, Errors: 0, RPS: 0.1, P95Ms: 12, DurationNs: 1e8, TimeSharePct: 0},
	}
	if !reflect.DeepEqual(callers, want) {
		t.Errorf("调用一侧的边：\n got %+v\nwant %+v", callers, want)
	}
	if len(dbNodes) != 1 || dbNodes[0].Id != "postgresql:orders" || dbNodes[0].Name != "postgresql:orders" || dbNodes[0].SuccessRate != 0.9 {
		t.Errorf("数据库节点：%+v", dbNodes)
	}
	// 库名为空：节点 Id 照旧，显示名不带末尾的冒号
	noName, _, _ := apm.FoldClientCalls([]apm.ClientCallGroup{{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "shop", DBSystem: "redis"}, Calls: 5, DurationNs: 1e6}}, nodeSet, ownNs, 100)
	if len(noName) != 1 || noName[0].Id != "redis:" || noName[0].Name != "redis" {
		t.Errorf("库名为空的数据库节点：%+v", noName)
	}
	if len(dbEdges) != 1 || dbEdges[0].Source != "shop/gateway" || dbEdges[0].ErrorRate != 0.1 || dbEdges[0].AvgMs != 2 {
		t.Errorf("服务 → 数据库的边：%+v", dbEdges)
	}
}

// GetTopology 带上调用一侧的边并标 CallerSide；行数到上限时标截断；这条查询失败时服务之间的图照样返回、CallerSide 为 false
func TestGetTopology_CallerEdges(t *testing.T) {
	sec := sqlpart.SinceSeconds(15 * time.Minute)
	timeConds, _ := TraceTimeCondition("Timestamp", 15*time.Minute, "", "")
	svcWhere := "SpanKind = " + apm.SQLSpanKindServer + " AND " + strings.Join(timeConds, " AND ")
	c1, _ := TraceTimeCondition("t1.Timestamp", 15*time.Minute, "", "")
	c2, _ := TraceTimeCondition("t2.Timestamp", 15*time.Minute, "", "")
	edgeWhere := betweenServices("t1", "t2") + " AND " + c1[0] + " AND " + c2[0]
	base := map[string]string{
		topologyNodesQuery(sec, svcWhere): `SELECT 'gateway', 'shop', '', 1.0, 1.0, 0, 1.0, 2.0, 1.0 WHERE 0`,
		topologyEdgesQuery(edgeWhere):     `SELECT 'shop', 'a', '', 'shop', 'b', '', 1, 1.0, 1.0, 1.0, 0.0, 1.0, 1.0 WHERE 0`,
	}
	clientQ := topologyClientQuery(timeConds, false)
	run := func(t *testing.T, clientRows string) *apm.Topology {
		t.Helper()
		canned := map[string]string{}
		for k, v := range base {
			canned[k] = v
		}
		if clientRows != "" {
			canned[clientQ] = clientRows
		}
		topo, err := NewTraceQueryRepository(&querytest.CannedClient{Db: querytest.SqliteDB(t), Canned: canned}).GetTopology(context.Background(), 15*time.Minute, "", "")
		if err != nil {
			t.Fatalf("GetTopology: %v", err)
		}
		return topo
	}

	t.Run("带上调用一侧的边", func(t *testing.T) {
		topo := run(t, `SELECT 'gateway', 'shop', 'dev', 'shop-dev', '', '', '', 'checkout.shop.svc.cluster.local', '8080', 120, 30, 30, 10004.0, 10010.0, 10020.0, 1.2e12, 1200.0
			UNION ALL SELECT 'gateway', 'shop', 'dev', 'shop-dev', 'redis', '0', '', '', '', 40, 0, 0, 1.0, 2.0, 878.004, 4.0e7, 40.0`)
		if !topo.CallerSide || topo.CallerEdgesTruncated {
			t.Errorf("CallerSide=%v Truncated=%v", topo.CallerSide, topo.CallerEdgesTruncated)
		}
		if len(topo.CallerEdges) != 1 || topo.CallerEdges[0].PeerHost != "checkout.shop.svc.cluster.local" || topo.CallerEdges[0].Errors != 30 ||
			topo.CallerEdges[0].Environment != "dev" || topo.CallerEdges[0].K8sNamespace != "shop-dev" {
			t.Errorf("调用一侧的边：%+v", topo.CallerEdges)
		}
		if e := topo.CallerEdges[0]; e.Calls != 120 || e.RPS != apm.RoundRPS(1200.0/900) { // 只送来一成：每秒次数按一共 1200 次算
			t.Errorf("收到 %d 次、每秒 %v 次", e.Calls, e.RPS)
		}
		if topo.CallerEdges[0].MaxMs != 10020 {
			t.Errorf("最慢的一次：%+v", topo.CallerEdges[0])
		}
		if len(topo.Nodes) != 1 || topo.Nodes[0].Id != "redis:0" {
			t.Errorf("数据库节点照旧：%+v", topo.Nodes)
		}
	})
	t.Run("到上限标截断", func(t *testing.T) {
		topo := run(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2001)
			SELECT 'gateway', 'shop', '', '', '', '', '', 'host-' || i, '', 10, 0, 0, 1.0, 2.0, 3.0, 100.0, 10.0 FROM n`)
		if !topo.CallerEdgesTruncated || len(topo.CallerEdges) != maxCallerEdgeRows {
			t.Errorf("Truncated=%v，%d 行", topo.CallerEdgesTruncated, len(topo.CallerEdges))
		}
	})
	t.Run("查询失败", func(t *testing.T) {
		topo := run(t, "")
		if topo.CallerSide || len(topo.CallerEdges) != 0 {
			t.Errorf("查询失败时不能说取到了：CallerSide=%v %+v", topo.CallerSide, topo.CallerEdges)
		}
	})
}

// 调用关系的按格统计：调用一侧的段一次扫描，数据库调用照旧并进 Edges，其余按（调用方、对端）成 Callers 并带失败数；
// 这条查询失败时服务之间的照样返回、CallerSide 为 false
func TestGetEdgeSeries_CallerSide(t *testing.T) {
	start, end := "2026-01-01T00:00:00Z", "2026-01-01T01:00:00Z"
	t1, _ := TraceTimeCondition("t1.Timestamp", 0, start, end)
	t2, _ := TraceTimeCondition("t2.Timestamp", 0, start, end)
	conds, _ := TraceTimeCondition("Timestamp", 0, start, end)
	q := edgeSeriesClientQuery(60, conds)
	for _, must := range []string{"SpanKind = " + apm.SQLSpanKindClient, "GROUP BY ServiceName, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort, bucket", sqlpart.EnvExpr(""), sqlpart.K8sNamespaceExpr(""), ServerFailureCond(), "'server.address'", "'url.full'"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺少 %q：\n%s", must, q)
		}
	}
	// 时刻列要从 DATETIME 列读出来才扫得进 time.Time
	run := func(t *testing.T, clientRows string) *apm.EdgeSeries {
		t.Helper()
		db := querytest.SqliteDB(t)
		querytest.MustExec(t, db, `CREATE TABLE ts(k TEXT, at DATETIME)`)
		querytest.MustExec(t, db, `INSERT INTO ts VALUES ('a', '2026-01-01 00:00:00'), ('b', '2026-01-01 00:01:00')`)
		canned := map[string]string{edgeSeriesServiceQuery(60, t1, t2): `SELECT 'shop', 'gateway', 'dev', 'shop', 'checkout', 'dev', at, 9, 27.0 FROM ts WHERE k = 'a'
			UNION ALL SELECT 'ops', 'legacy', '', 'ops', 'store', '', at, 2, 1.0 FROM ts WHERE k = 'a'`}
		if clientRows != "" {
			canned[q] = clientRows
		}
		s, err := NewTraceQueryRepository(&querytest.CannedClient{Db: db, Canned: canned}).GetEdgeSeries(context.Background(), "shop", start, end, 60)
		if err != nil {
			t.Fatalf("GetEdgeSeries: %v", err)
		}
		return s
	}
	s := run(t, `SELECT 'gateway', 'shop', 'dev', 'shop-dev', '', '', '', 'checkout', '8080', at, 10, 4, 10004.0 FROM ts WHERE k = 'a'
		UNION ALL SELECT 'gateway', 'shop', 'dev', 'shop-dev', '', '', '', 'checkout', '8080', at, 5, 5, 10004.0 FROM ts WHERE k = 'b'
		UNION ALL SELECT 'gateway', 'shop', 'dev', 'shop-dev', 'redis', '0', '', '', '', at, 7, 0, 1.0 FROM ts WHERE k = 'a'`)
	if !s.CallerSide || len(s.Callers) != 1 || s.Callers[0].Calls != 15 || len(s.Callers[0].Points) != 2 || s.Callers[0].Points[1].Errors != 5 ||
		s.Callers[0].Environment != "dev" || s.Callers[0].K8sNamespace != "shop-dev" {
		t.Errorf("调用一侧：%+v", s.Callers)
	}
	ids := []string{}
	for _, e := range s.Edges {
		ids = append(ids, e.Source+">"+e.Target)
	}
	// 两端带环境的 Id 与拓扑同一拼法；没报环境的与以前的「命名空间/服务名」相同
	if strings.Join(ids, ",") != "ops/legacy>ops/store,shop/gateway@dev>redis:0,shop/gateway@dev>shop/checkout@dev" {
		t.Errorf("服务之间与数据库：%v", ids)
	}
	if s := run(t, ""); s.CallerSide || len(s.Callers) != 0 || len(s.Edges) != 2 {
		t.Errorf("调用一侧查询失败：%+v", s)
	}
}

// 拓扑按（命名空间，服务名，环境）分：同一个命名空间与服务名的两个环境是两个节点，边的两端带各自的环境；
// 没报环境的节点 Id 与以前的「命名空间/服务名」相同
func TestGetTopology_ByEnvironment(t *testing.T) {
	sec := sqlpart.SinceSeconds(15 * time.Minute)
	timeConds, _ := TraceTimeCondition("Timestamp", 15*time.Minute, "", "")
	svcWhere := "SpanKind = " + apm.SQLSpanKindServer + " AND " + strings.Join(timeConds, " AND ")
	c1, _ := TraceTimeCondition("t1.Timestamp", 15*time.Minute, "", "")
	c2, _ := TraceTimeCondition("t2.Timestamp", 15*time.Minute, "", "")
	edgeWhere := betweenServices("t1", "t2") + " AND " + c1[0] + " AND " + c2[0]
	nodesQ, edgesQ := topologyNodesQuery(sec, svcWhere), topologyEdgesQuery(edgeWhere)
	for _, must := range []string{"GROUP BY ServiceName, ns, env", sqlpart.EnvExpr(""), "LIMIT 5000", "Timestamp >= now() - INTERVAL 900 SECOND"} {
		if !strings.Contains(nodesQ+svcWhere, must) {
			t.Errorf("节点查询缺 %q", must)
		}
	}
	for _, must := range []string{"GROUP BY srcNs, srcName, srcEnv, dstNs, dstName, dstEnv", sqlpart.EnvExpr("t1"), sqlpart.EnvExpr("t2"), "LIMIT 20000", "Timestamp >= now() - INTERVAL 900 SECOND"} {
		if !strings.Contains(edgesQ+edgeWhere, must) {
			t.Errorf("边查询缺 %q", must)
		}
	}
	// 服务节点的行里有数组列（分位数），测试用的库造不出，Id 的拼法按 apm.ServiceNodeID 测；
	// 这里测调用一侧：调用方带环境时，服务 → 数据库的边认得出拓扑里带环境的节点
	nodeSet := map[string]bool{"shop/gateway@dev": true, "ops/legacy": true}
	_, dbEdges, callers := apm.FoldClientCalls([]apm.ClientCallGroup{
		{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev", DBSystem: "redis", DBName: "0"}, Calls: 10, DurationNs: 1e7},
		{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "shop", Environment: "prod", K8sNamespace: "shop-prod", DBSystem: "redis", DBName: "0"}, Calls: 5, DurationNs: 1e7},
		{ClientCallKey: apm.ClientCallKey{Service: "legacy", Namespace: "ops", DBSystem: "redis", DBName: "0"}, Calls: 1, DurationNs: 1e6},
		{ClientCallKey: apm.ClientCallKey{Service: "gateway", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev", PeerHost: "checkout"}, Calls: 3, DurationNs: 1e6},
	}, nodeSet, map[string]float64{}, 100)
	var sources []string
	for _, e := range dbEdges {
		sources = append(sources, e.Source)
	}
	if strings.Join(sources, ",") != "shop/gateway@dev,ops/legacy" {
		t.Errorf("服务 → 数据库的边的调用方：%v", sources)
	}
	if len(callers) != 1 || callers[0].Environment != "dev" || callers[0].K8sNamespace != "shop-dev" {
		t.Errorf("调用一侧的边带环境与 K8s 命名空间：%+v", callers)
	}
}

// 快照的那一条：每一分钟自己的数与合计在同一条汇总里，只扫一遍、分组与上限不变；页面现查的不带
func TestTopologyClientQuery_ByMinute(t *testing.T) {
	conds := []string{"Timestamp >= now() - INTERVAL 900 SECOND"}
	plain, byMinute := topologyClientQuery(conds, false), topologyClientQuery(conds, true)
	if strings.Contains(plain, "minutes") {
		t.Errorf("页面现查的不该带每分钟的数：\n%s", plain)
	}
	if strings.Contains(plain, "addresses") {
		t.Errorf("页面现查的不该带地址：\n%s", plain)
	}
	for _, want := range []string{"AS minutes", "AS minuteCalls", "AS minuteErrors", "AS minuteNs", "AS addresses"} {
		if !strings.Contains(byMinute, want) {
			t.Errorf("缺 %q：\n%s", want, byMinute)
		}
	}
	tail := func(q string) string { return q[strings.Index(q, "FROM otel_traces"):] }
	if strings.Count(byMinute, "SELECT") != 1 || tail(plain) != tail(byMinute) {
		t.Errorf("读的范围、分组、上限该与原来相同：\n%s", byMinute)
	}
}
