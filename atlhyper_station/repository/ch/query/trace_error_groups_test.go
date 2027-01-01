package query

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// dev / prod 共用 ClickHouse：错误合并的每条查询都要带时间范围与 LIMIT，只看出错的 span
func TestErrorGroupQueries_Bounded(t *testing.T) {
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "checkout", Operation: "POST /checkout", Group: true}
	_, args := newErrorScope(q, timeRange{q.From, q.To}).where()
	if len(args) != 7 {
		t.Fatalf("起止 + 服务 + 操作 + 类型 + 对端 + 类别 共 7 个参数：%v", args)
	}
	e := newErrorScope(q, timeRange{q.From, q.To}).build()
	if len(e.args) != 3+7 {
		t.Fatalf("日志子查询的起止 + 服务，再是 7 个：%v", e.args)
	}
	baseline, bargs := errorBaselineSQL(q, q.From, q.To, 7, nil)
	if len(bargs) != 7*2+1+7*2+5 {
		t.Errorf("日志子查询与段各按过去 7 天每天一段起止，各带服务；再 5 个筛选：%d", len(bargs))
	}
	queries := map[string]string{
		"分组":   errorGroupsSQL(e),
		"分桶":   errorSeriesSQL(e, 60),
		"样例":   errorSamplesSQL(e, 3),
		"同一时段": baseline,
		"请求数":  errorRequestsSQL(),
		"分布":   errorDimensionsSQL(e),
	}
	for name, sql := range queries {
		// 日志子查询自己也带时间范围与 LIMIT（TestErrorGroups_SameSpanLogsSubquery）
		if i := strings.Index(sql, "FROM otel_logs"); i >= 0 {
			sub := sql[i:strings.Index(sql, ") AS l USING (TraceId, SpanId)")]
			if !strings.Contains(sub, "Timestamp >= ? AND Timestamp < ?") || !strings.Contains(sub, "LIMIT ") {
				t.Errorf("%s：日志子查询没有时间范围或 LIMIT\n%s", name, sub)
			}
		} else if name != "请求数" {
			t.Errorf("%s：没有认同一段日志里的异常\n%s", name, sql)
		}
		if !strings.Contains(sql, "LIMIT") {
			t.Errorf("%s：没有 LIMIT\n%s", name, sql)
		}
		if !strings.Contains(sql, "Timestamp >= ?") || !strings.Contains(sql, "Timestamp < ?") {
			t.Errorf("%s：没有时间范围\n%s", name, sql)
		}
		if name != "请求数" && !strings.Contains(sql, "StatusCode = 'Error'") {
			t.Errorf("%s：没有只看出错的 span\n%s", name, sql)
		}
	}
	// 按服务 + 类型 + 操作分组，⛔ 不按信息文字
	for _, name := range []string{"分组", "分桶", "同一时段"} {
		sql := queries[name]
		groupBy := sql[strings.Index(sql, "GROUP BY"):]
		if strings.Contains(groupBy, "StatusMessage") || strings.Contains(groupBy, "msg") || !strings.Contains(groupBy, errorGroupByCol) {
			t.Errorf("%s：分组键不对\n%s", name, groupBy)
		}
	}
}

func TestErrorGroupStep(t *testing.T) {
	cases := map[time.Duration]int{15 * time.Minute: 60, time.Hour: 60, 6 * time.Hour: 300, 24 * time.Hour: 1800, 7 * 24 * time.Hour: 10800}
	for w, want := range cases {
		if got := apm.ErrorGroupStep(w); got != want {
			t.Errorf("%s：%d，期望 %d", w, got, want)
		}
		if n := int(w / (time.Duration(apm.ErrorGroupStep(w)) * time.Second)); n > 120 {
			t.Errorf("%s：%d 个桶太多", w, n)
		}
	}
}

// 样例请求的根：按 TraceId 精确查、带时间范围与 LIMIT（共用 ClickHouse）
func TestSampleRootsSQL_Bounded(t *testing.T) {
	q := sampleRootsSQL(3)
	for _, want := range []string{"TraceId IN (?, ?, ?)", "Timestamp >= ?", "Timestamp < ?", "LIMIT 3", "GROUP BY TraceId", "AS candParent"} {
		if !strings.Contains(q, want) {
			t.Errorf("缺 %q\n%s", want, q)
		}
	}
}

// 错误的类别是分组键的一部分；归到「调用方的问题」只看状态码与 error.type 这些枚举（4xx、gRPC 调用方的那几种、工具被退回），
// 服务的错误率、成功率不数它们
func TestErrorClassExpr(t *testing.T) {
	cls := errorClassExpr()
	for _, want := range []string{"BETWEEN 400 AND 499", "rpc.grpc.status_code", "IN (3, 5, 6, 7, 9, 11, 16)",
		"'execute_tool'", "'invalid_params'", "'unknown_tool'", "'permission_denied'", "'not_found'", "'client'"} {
		if !strings.Contains(cls, want) {
			t.Errorf("类别的写法缺 %q：%s", want, cls)
		}
	}
	if strings.Contains(cls, "tool_error'") {
		t.Errorf("工具真的出错（tool_error）不算调用方的问题：%s", cls)
	}
	if !strings.Contains(errorKeyCols(errorTypeExpr), cls+" AS cls") || !strings.HasSuffix(errorGroupByCol, ", cls") {
		t.Errorf("类别要进分组键：%s / %s", errorKeyCols(errorTypeExpr), errorGroupByCol)
	}
	if !strings.Contains(serverFailureCond(), "StatusCode = 'Error' AND "+cls+" = ''") {
		t.Errorf("服务的失败 = 标了出错且不是调用方的问题：%s", serverFailureCond())
	}
}

// 同名的服务在两个命名空间 / 两个环境里的同一种错误分成两种：分组键、各服务的请求数都带命名空间与环境；
// 只看一种时按命名空间与环境精确筛（查询条数不变）
func TestErrorGroupQueries_ByNamespaceAndEnv(t *testing.T) {
	if errorGroupByCol != "ServiceName, ns, env, err_type, op, peer, cls" {
		t.Errorf("分组键：%s", errorGroupByCol)
	}
	for _, want := range []string{sqlpart.ServiceNamespaceExpr("") + " AS ns", sqlpart.EnvExpr("") + " AS env"} {
		if !strings.Contains(errorKeyCols(errorTypeExpr), want) {
			t.Errorf("分组键的列缺 %q：%s", want, errorKeyCols(errorTypeExpr))
		}
	}
	if req := errorRequestsSQL(); !strings.Contains(req, "GROUP BY ServiceName, ns, env") || !strings.Contains(req, sqlpart.EnvExpr("")+" AS env") {
		t.Errorf("入口请求数要按（服务名，命名空间，环境）：%s", req)
	}
	if sql := errorGroupsSQL(errorSQL{from: "otel_traces", where: "1", typeExpr: errorTypeExpr}); strings.Contains(sql, "any(") {
		t.Errorf("命名空间不再随手取一个：%s", sql)
	}
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	prod := "prod"
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "checkout", Namespace: "shop", Env: &prod, Operation: "POST /checkout", Group: true}
	where, args := newErrorScope(q, timeRange{q.From, q.To}).where()
	if len(args) != 9 || !strings.Contains(where, sqlpart.EnvExpr("")+" = ?") || !strings.Contains(where, sqlpart.ServiceNamespaceExpr("")+" = ?") {
		t.Errorf("起止 + 服务 + 命名空间 + 环境 + 操作 + 类型 + 对端 + 类别 共 9 个参数：%v\n%s", args, where)
	}
	if _, bargs := errorBaselineSQL(q, q.From, q.To, 7, nil); len(bargs) != 7*2+1+7*2+7 {
		t.Errorf("同一时段也按命名空间与环境筛：%d", len(bargs))
	}
	// 不给命名空间与环境（旧指纹那一种、列表）时不筛：与以前同样的条件
	q.Namespace, q.Env = "", nil
	if _, args := newErrorScope(q, timeRange{q.From, q.To}).where(); len(args) != 7 {
		t.Errorf("不筛命名空间与环境时 7 个参数：%v", args)
	}
}

// 样例认同一段日志里的异常：日志子查询带时间范围与 LIMIT，只取带异常属性、带 SpanId、WARN 及以上的行，按 TraceId, SpanId 聚合后 LEFT JOIN
func TestErrorGroups_SameSpanLogsSubquery(t *testing.T) {
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "shop/checkout"}
	e := newErrorScope(q, timeRange{q.From, q.To}).build()
	args := e.args
	sql := errorSamplesSQL(e, 3)
	sub := sql[strings.Index(sql, "FROM otel_logs"):]
	sub = sub[:strings.Index(sub, ") AS l USING (TraceId, SpanId)")]
	for _, must := range []string{"Timestamp >= ? AND Timestamp < ?", "SpanId != ''", logExceptionCondition, "'WARN'", "'ERROR'",
		"ServiceName = ?", "GROUP BY TraceId, SpanId", "LIMIT 20000"} {
		if !strings.Contains(sub, must) {
			t.Errorf("日志子查询缺 %s:\n%s", must, sub)
		}
	}
	for _, never := range []string{"'INFO'", "'DEBUG'", "Body"} {
		if strings.Contains(sub, never) {
			t.Errorf("日志子查询不该有 %s:\n%s", never, sub)
		}
	}
	if !strings.Contains(sql, "otel_traces LEFT JOIN (") {
		t.Errorf("出错的段 LEFT JOIN 日志子查询（没有日志的段照样在）:\n%s", sql)
	}
	// 参数：日志子查询的起止（止往后放 errorLogsLag）+ 服务，再是段的起止 + 服务
	if len(args) != 6 || args[1] != q.To.Add(errorLogsLag) || args[3] != q.From || args[4] != q.To {
		t.Errorf("参数：%v", args)
	}
	// 来源：有异常事件为 span_event，没有时同一段日志的为 log_record，都没有为只有状态
	for _, must := range []string{"'span_event'", "'log_record'", "'status_message'", "AS src", "AS code_file", "AS code_line",
		"code.file.path", "code.filepath"} {
		if !strings.Contains(sql, must) {
			t.Errorf("样例缺 %s:\n%s", must, sql)
		}
	}
	// 不要日志时与以前一样只查出错的段
	if src, _, args := newErrorScope(q, timeRange{q.From, q.To}).sql(false); src != "otel_traces" || len(args) != 3 {
		t.Errorf("不带日志：%s %v", src, args)
	}
}

// 错误类型：span 事件的，没有时取同一段日志记录里的（第 5 版）；带 EventTypesOnly 时只认 span 事件（第 4 版，拆之前那一种）
func TestErrorGroups_TypeFromSameSpanLog(t *testing.T) {
	if !strings.Contains(errorTypeExpr, eventTypeExpr+" != ''") || !strings.Contains(errorTypeExpr, logTypeCol) {
		t.Errorf("错误类型先事件后日志：%s", errorTypeExpr)
	}
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "shop/checkout", Operation: "POST /pay", Group: true}
	e := newErrorScope(q, timeRange{q.From, q.To}).build()
	groups := errorGroupsSQL(e)
	if !strings.Contains(groups, errorTypeExpr+" AS err_type") || !strings.Contains(e.where, errorTypeExpr+" = ?") {
		t.Errorf("分组键与按类型筛都用先事件后日志的类型：\n%s\n%s", groups, e.where)
	}
	if !strings.Contains(groups, typeFromLogsExpr+" AS from_logs") {
		t.Errorf("分组给出类型来自日志的次数：\n%s", groups)
	}
	q.EventTypesOnly = true
	old := newErrorScope(q, timeRange{q.From, q.To}).build()
	if old.typeExpr != eventTypeExpr || !strings.Contains(errorGroupsSQL(old), eventTypeExpr+" AS err_type") || strings.Contains(old.where, logTypeCol+")") {
		t.Errorf("只认 span 事件：%s\n%s", old.typeExpr, old.where)
	}
}

// 分组之后的几条（分桶、样例、同一时段、分布）只取已分出的几种所在服务的日志
func TestErrorGroups_LogsSubqueryScopedToGroupServices(t *testing.T) {
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour)}
	if all := newErrorScope(q, timeRange{q.From, q.To}).build(); strings.Contains(all.from, "ServiceName") {
		t.Errorf("分组那一条不知道服务，不筛：%s", all.from)
	}
	services := groupServices([]apm.ErrorGroupStat{{ErrorGroupKey: apm.ErrorGroupKey{Service: "checkout"}}, {ErrorGroupKey: apm.ErrorGroupKey{Service: "gateway"}}, {ErrorGroupKey: apm.ErrorGroupKey{Service: "checkout"}}})
	sc := newErrorScope(q, timeRange{q.From, q.To})
	sc.services = services
	e := sc.build()
	if !strings.Contains(e.from, "ServiceName IN (?, ?)") || len(e.args) != 2+2+2 || e.args[2] != "checkout" || e.args[3] != "gateway" {
		t.Errorf("只取两个服务的日志：%s %v", e.from, e.args)
	}
	baseline, bargs := errorBaselineSQL(q, q.From, q.To, 7, services)
	if !strings.Contains(baseline, "ServiceName IN (?, ?)") || len(bargs) != 7*2+2+7*2 {
		t.Errorf("同一时段的日志子查询同样只取这两个服务：%d\n%s", len(bargs), baseline)
	}
}

// 样例多带出错那一段的 code.*、http.route 与同一段日志的函数名（现行名与旧名都认；旧约定的函数名拼上 code.namespace）
func TestErrorSamples_CodeAttributesAndRoute(t *testing.T) {
	from := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	q := repository.ErrorGroupsQuery{From: from, To: from.Add(time.Hour), Service: "shop/checkout"}
	sql := errorSamplesSQL(newErrorScope(q, timeRange{q.From, q.To}).build(), 3)
	for _, must := range []string{"AS code_func", "AS span_code_file", "AS span_code_line", "AS span_code_func", "AS route",
		"SpanAttributes['code.file.path']", "SpanAttributes['code.filepath']", "SpanAttributes['code.lineno']",
		"SpanAttributes['code.function.name']", "SpanAttributes['code.function']", "SpanAttributes['code.namespace']",
		"SpanAttributes['http.route']", "LogAttributes['code.function.name']", "AS l_func", "AS version", "ResourceAttributes['service.version']"} {
		if !strings.Contains(sql, must) {
			t.Errorf("样例缺 %s", must)
		}
	}
	// 阳性对照：原有的列还在
	if !strings.Contains(sql, "AS code_file") {
		t.Error("原有的 code_file 不见了")
	}
	if got := codeFunctionExpr("SpanAttributes"); !strings.Contains(got, "concat(SpanAttributes['code.namespace'], '.', SpanAttributes['code.function'])") {
		t.Errorf("旧约定拼函数名：%s", got)
	}
}
