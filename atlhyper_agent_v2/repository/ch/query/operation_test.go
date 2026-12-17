package query

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/apm"
)

// sqlCapture 记下每条查询的文本，结果一律为空（只看查询怎么写）
type sqlCapture struct {
	sdk.ClickHouseClient
	db      *sql.DB
	mu      sync.Mutex
	queries []string
}

func newSQLCapture(t *testing.T) *sqlCapture {
	t.Helper()
	return &sqlCapture{db: sqliteDB(t)}
}

func (c *sqlCapture) record(q string) {
	c.mu.Lock()
	c.queries = append(c.queries, q)
	c.mu.Unlock()
}

func (c *sqlCapture) Query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.record(q)
	return c.db.QueryContext(ctx, "SELECT 1 WHERE 0")
}

func (c *sqlCapture) QueryRow(ctx context.Context, q string, args ...any) *sql.Row {
	c.record(q)
	return c.db.QueryRowContext(ctx, "SELECT 1 WHERE 0")
}

// renamedAttrs 有旧名字的属性
func renamedAttrs() []apm.SpanAttr {
	return []apm.SpanAttr{
		apm.AttrHTTPMethod, apm.AttrHTTPStatus, apm.AttrURLFull, apm.AttrURLPath, apm.AttrServerAddress, apm.AttrServerPort,
		apm.AttrDBSystem, apm.AttrDBNamespace, apm.AttrDBOperation, apm.AttrDBCollection, apm.AttrDBQueryText,
	}
}

// 阳性对照：查询里出现一个属性的新名字，就必须同时认它的旧名字（反过来也一样）
func TestTraceQueries_ReadBothAttributeConventions(t *testing.T) {
	c := newSQLCapture(t)
	r := &traceRepository{client: c}
	ctx := context.Background()
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	_, _ = r.ListTraces(ctx, "gateway", apm.ServiceScope{}, "GET /api/tracks/{id}", 0, 50, time.Hour, "", "", "", "404", "GET")
	_, _ = r.ListTraces(ctx, "gateway", apm.ServiceScope{}, "", 0, 50, time.Hour, "", "", "", "5xx", "")
	_, _ = r.ListOperations(ctx, time.Hour, "", "")
	_, _ = r.GetHTTPStats(ctx, "gateway", apm.ServiceScope{}, time.Hour, "", "")
	_, _ = r.GetDBStats(ctx, "gateway", apm.ServiceScope{}, time.Hour, "", "")
	_, _ = r.GetTopology(ctx, time.Hour, "", "")
	_, _ = r.GetTraceCorrelations(ctx, "gateway", apm.ServiceScope{}, "GET /api/tracks/{id}", apm.CorrelationModeFailure, time.Hour, "", "")
	_, _ = r.GetErrorGroups(ctx, repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "gateway", Operation: "POST /x", Group: true, Samples: 3})

	quoted := func(n string) string { return "'" + n + "'" }
	seen := map[string]bool{}
	for _, q := range c.queries {
		for _, a := range renamedAttrs() {
			names := a.Names()
			has := 0
			for _, n := range names {
				if strings.Contains(q, quoted(n)) {
					has++
				}
			}
			if has > 0 {
				seen[a.Name] = true
			}
			if has > 0 && has < len(names) {
				t.Errorf("查询只认了 %v 的一部分名字：\n%s", names, q)
			}
		}
	}
	for _, want := range []string{apm.AttrHTTPMethod.Name, apm.AttrHTTPStatus.Name, apm.AttrDBSystem.Name, apm.AttrServerAddress.Name} {
		if !seen[want] {
			t.Errorf("阳性对照：没有一条查询读到 %s（装置没起作用）", want)
		}
	}
}

// 接口统计、错误分组按操作名（apm.OperationOf 的 SQL 写法）聚合，⛔ 不按原始段名
func TestTraceQueries_GroupByOperationRule(t *testing.T) {
	c := newSQLCapture(t)
	r := &traceRepository{client: c}
	ctx := context.Background()
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	_, _ = r.ListOperations(ctx, time.Hour, "", "")
	_, _ = r.GetErrorGroups(ctx, repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Series: true, Samples: 1})
	op := operationExpr()
	if len(c.queries) < 2 {
		t.Fatalf("查询太少：%d", len(c.queries))
	}
	for _, q := range c.queries {
		gb := strings.Index(q, "GROUP BY")
		if gb < 0 {
			continue
		}
		if regexp.MustCompile(`GROUP BY[^\n]*\bSpanName\b`).MatchString(q[gb:]) {
			t.Errorf("按原始段名分组：\n%s", q)
		}
		if !strings.Contains(q, op) {
			t.Errorf("没有用操作名规则：\n%s", q)
		}
	}
}

// 规则与属性名只有一处：查询文件里 ⛔ 不另写 HTTP / URL / 对端 / 数据库 / 远程调用属性的字面量
func TestNoAttributeLiteralsOutsideOperationRule(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	lit := regexp.MustCompile(`(SpanAttributes\[\s*'|spanAttrs\[\s*")(http|url|server|net|peer|db|rpc)\.`)
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "operation.go" {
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
	// 阳性对照：同一个正则在一行已知的写法上必须命中
	if !lit.MatchString(`SELECT SpanAttributes['http.method']`) || checked == 0 {
		t.Fatal("装置没起作用")
	}
}

func TestSpanAttrExpr(t *testing.T) {
	got := spanAttrExpr(apm.AttrHTTPMethod)
	want := "if(SpanAttributes['http.request.method'] != '', SpanAttributes['http.request.method'], SpanAttributes['http.method'])"
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if got := spanAttrExpr(apm.AttrHTTPRoute); got != "SpanAttributes['http.route']" {
		t.Errorf("没有旧名字时直接取：%s", got)
	}
	if got := sqlString(`a'b\c`); got != `'a\'b\\c'` {
		t.Errorf("字面量转义：%s", got)
	}
}

// 操作名规则的 SQL 与 Go（apm.OperationOf）用同一组常量
func TestOperationExpr_MirrorsGoRule(t *testing.T) {
	op := operationExpr()
	for _, p := range apm.FoldSegmentPatterns {
		if !strings.Contains(op, sqlString(p)) {
			t.Errorf("折叠的写法 %s 不在 SQL 里", p)
		}
	}
	for _, s := range []string{sqlString(apm.FoldPlaceholder), "'url.template'", "'http.route'", "'rpc.service'", "'url.full'", "'http.target'", "SpanKind = 'Client'"} {
		if !strings.Contains(op, s) {
			t.Errorf("SQL 里缺 %s", s)
		}
	}
	peer := peerExpr()
	for _, s := range []string{"'peer.service'", "'server.address'", "'net.peer.name'", "'db.system.name'", "'db.system'"} {
		if !strings.Contains(peer, s) {
			t.Errorf("对端的 SQL 里缺 %s", s)
		}
	}
}

// 生成的表达式里不能有字面的 ?：clickhouse-go 带参数绑定时把它当占位符（查询报 have no arg for param ?）
func TestRuleExprs_NoLiteralQuestionMark(t *testing.T) {
	exprs := map[string]string{"操作名": operationExpr(), "对端": peerExpr(), "路径": targetPathExpr(), "认根": rootCandidateCols(), "状态码": httpStatusExpr()}
	for name, e := range exprs {
		if strings.Contains(e, "?") {
			t.Errorf("%s 的 SQL 里有字面的 ?：\n%s", name, e)
		}
	}
	// 阳性对照：查询串的写法在 Go 的 RE2 里确实匹配 ?（ClickHouse 用同一种正则）
	if got := regexp.MustCompile(queryStringPattern).ReplaceAllString("/a/b?x=1", ""); got != "/a/b" {
		t.Errorf("查询串的写法没去掉查询串：%q", got)
	}
}
