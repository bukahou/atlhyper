package query

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

func conformanceQueries(t *testing.T) []string {
	t.Helper()
	c := newSQLCapture(t)
	r := &conformanceRepository{client: c}
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	_, _ = r.CheckConformance(context.Background(), from, from.Add(apm.ConformanceWindow), "")
	// 链路查询没有结果时不再查日志与指标：另外直接取那两条
	return append(c.queries, conformanceLogQuery(2), conformanceMetricQuery(2))
}

// 三条查询都带时间范围与 LIMIT；只读段属性、日志属性的键子列（不读值、不读异常事件的属性）；每个服务每组名字有上限
func TestConformanceQueries_BoundedAndKeysOnly(t *testing.T) {
	qs := conformanceQueries(t)
	if len(qs) != 3 {
		t.Fatalf("应有链路、日志、指标三条查询，实际 %d 条", len(qs))
	}
	readsValues := regexp.MustCompile(`(SpanAttributes|LogAttributes)\s*\[|Events\.Attributes|mapValues|SpanAttributes\.values|LogAttributes\.values`)
	// 阳性对照：读值的写法装置认得出
	for _, bad := range []string{`SpanAttributes['http.route']`, `LogAttributes[ 'x']`, `Events.Attributes[1]`, `mapValues(SpanAttributes)`} {
		if !readsValues.MatchString(bad) {
			t.Fatalf("装置没起作用：%s", bad)
		}
	}
	timeRange := regexp.MustCompile(`(Timestamp|TimeUnix) >= \? AND (Timestamp|TimeUnix) < \?`)
	limit := regexp.MustCompile(`LIMIT \d+\s*$`)
	for _, q := range qs {
		if readsValues.MatchString(q) {
			t.Errorf("读了段属性或日志属性的值：\n%s", q)
		}
		if !timeRange.MatchString(q) {
			t.Errorf("没有时间范围：\n%s", q)
		}
		if !limit.MatchString(strings.TrimSpace(q)) {
			t.Errorf("没有 LIMIT：\n%s", q)
		}
	}
	trace, logs, metrics := qs[0], qs[1], qs[2]
	capped := fmt.Sprintf("groupUniqArrayArray(%d)", apm.ConformanceKeysLimit)
	if strings.Count(trace, capped+"(ResourceAttributes.keys)") != 1 || strings.Count(trace, capped+"(SpanAttributes.keys)") != 1 {
		t.Errorf("链路查询：资源属性与段属性的键都要从键子列取、各限 %d 个：\n%s", apm.ConformanceKeysLimit, trace)
	}
	if !strings.Contains(trace, "has(Events.Name, 'exception')") {
		t.Errorf("链路查询：异常事件只看事件名：\n%s", trace)
	}
	if !strings.Contains(logs, "has(LogAttributes.keys, 'exception.type')") || !strings.Contains(logs, "ServiceName IN (?, ?)") {
		t.Errorf("日志查询：异常属性只看键、只查链路里见到的服务：\n%s", logs)
	}
	if !strings.Contains(metrics, fmt.Sprintf("LIMIT %d BY ServiceName, ns, env", apm.ConformanceKeysLimit)) {
		t.Errorf("指标查询：每个服务的指标名要有上限：\n%s", metrics)
	}
	for _, tbl := range []string{"otel_metrics_sum", "otel_metrics_gauge", "otel_metrics_histogram"} {
		if !strings.Contains(metrics, "FROM "+tbl) {
			t.Errorf("指标查询少了 %s", tbl)
		}
	}
	// 资源属性的名字都在对照表里（与其他查询同一道守门）
	known := map[string]bool{}
	for _, a := range apm.ResourceAttrs() {
		for _, n := range a.Names() {
			known[n] = true
		}
	}
	res := regexp.MustCompile(`ResourceAttributes\['([^']+)'\]`)
	for _, q := range qs {
		for _, m := range res.FindAllStringSubmatch(q, -1) {
			if !known[m[1]] {
				t.Errorf("资源属性 %q 不在对照表里", m[1])
			}
		}
	}
	if !strings.Contains(trace, "ResourceAttributes['container.image.tag']") {
		t.Errorf("版本与镜像标签要比：\n%s", trace)
	}
}

// 参数：每段子查询各一份时间范围与服务名
func TestConformanceArgs(t *testing.T) {
	from, to := time.Unix(0, 0), time.Unix(900, 0)
	got := conformanceArgs(from, to, []string{"checkout", "gateway"}, 3)
	if len(got) != 12 || got[0] != from || got[1] != to || got[2] != "checkout" || got[4] != from {
		t.Errorf("参数 = %v", got)
	}
	if n := strings.Count(conformanceMetricQuery(2), "?"); n != 12 {
		t.Errorf("指标查询的占位 %d 个，与参数个数不一致", n)
	}
	if n := strings.Count(conformanceLogQuery(2), "?"); n != 4 {
		t.Errorf("日志查询的占位 %d 个", n)
	}
}

// 合成：一个服务每种段一行合成一份；资源属性的键取并集、去重排序；数相加；到上限标出来
func TestAssembleConformance(t *testing.T) {
	gw := conformanceKey{"shop", "gateway", "prod"}
	co := conformanceKey{"shop", "checkout", ""}
	many := make([]string, apm.ConformanceKeysLimit)
	for i := range many {
		many[i] = fmt.Sprintf("app.k%03d", i)
	}
	rows := []conformanceKindRow{
		{key: gw, kind: apm.SpanKindServer, spans: 10, errs: 2, exc: 1, ver: 10, verImg: 10,
			resKeys: []string{"service.name", "k8s.pod.name"}, spanKeys: []string{"http.route", "http.request.method", "http.route"}},
		{key: gw, kind: apm.SpanKindClient, spans: 5, errs: 1, ver: 5, verImg: 5,
			resKeys: []string{"service.name", "deployment.environment.name"}, spanKeys: []string{"server.address"}},
		{key: co, kind: apm.SpanKindServer, spans: 3, resKeys: []string{"service.name"}, spanKeys: many},
	}
	out := assembleConformance(rows)
	if len(out) != 2 || out[0].Name != "checkout" || out[1].Name != "gateway" {
		t.Fatalf("按命名空间、服务名、环境排：%+v", out)
	}
	g := out[1]
	if strings.Join(g.ResourceKeys, ",") != "deployment.environment.name,k8s.pod.name,service.name" {
		t.Errorf("资源属性的键 = %v", g.ResourceKeys)
	}
	if g.ErrorSpans != 3 || g.ExceptionEvents != 1 || g.VersionSpans != 15 || g.VersionFromImage != 15 {
		t.Errorf("数相加：%+v", g)
	}
	if len(g.SpanKinds) != 2 || g.SpanKinds[0].Kind != apm.SpanKindClient || strings.Join(g.SpanKeys(apm.SpanKindServer), ",") != "http.request.method,http.route" {
		t.Errorf("段的种类与键：%+v", g.SpanKinds)
	}
	if g.Truncated || !out[0].Truncated {
		t.Errorf("到上限才标：gateway=%v checkout=%v", g.Truncated, out[0].Truncated)
	}
	if out[0].Metrics == nil || g.SpanKeys(apm.SpanKindProducer) != nil {
		t.Error("指标为空数组；没有的段种类为 nil")
	}
}

// 服务数到上限后多出来的不再合进来
func TestAssembleConformance_ServiceLimit(t *testing.T) {
	var rows []conformanceKindRow
	for i := 0; i < apm.ConformanceServicesLimit+3; i++ {
		rows = append(rows, conformanceKindRow{key: conformanceKey{"shop", fmt.Sprintf("svc-%04d", i), ""}, kind: apm.SpanKindServer, spans: 1})
	}
	if got := len(assembleConformance(rows)); got != apm.ConformanceServicesLimit {
		t.Errorf("服务数 = %d", got)
	}
}

// 立刻重查只查一个服务名：链路查询按 ServiceName = ? 取（不扫别的服务），同样带时间范围与 LIMIT；全部服务的自查不带这一条
func TestConformanceTraceQuery_OneService(t *testing.T) {
	c := &argCapture{sqlCapture: newSQLCapture(t)}
	r := &conformanceRepository{client: c}
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	_, _ = r.CheckConformance(context.Background(), from, from.Add(apm.ConformanceWindow), "gateway")
	if len(c.queries) != 1 || len(c.args) != 1 {
		t.Fatalf("链路查询没有结果时只查一条，实际 %d 条", len(c.queries))
	}
	q := c.queries[0]
	if !strings.Contains(q, "AND ServiceName = ?") || strings.Contains(q, "ServiceName != ''") {
		t.Errorf("只查这个服务名：\n%s", q)
	}
	if !regexp.MustCompile(`Timestamp >= \? AND Timestamp < \?`).MatchString(q) || !regexp.MustCompile(`LIMIT \d+\s*$`).MatchString(strings.TrimSpace(q)) {
		t.Errorf("要带时间范围与 LIMIT：\n%s", q)
	}
	if got := c.args[0]; len(got) != 3 || got[2] != "gateway" {
		t.Errorf("参数 = %v，要 [from, to, 服务名]", got)
	}
	// 阳性对照：全部服务的自查不带服务名条件
	if all := conformanceTraceQuery(false); strings.Contains(all, "ServiceName = ?") || !strings.Contains(all, "ServiceName != ''") {
		t.Errorf("全部服务的自查：\n%s", all)
	}
}
