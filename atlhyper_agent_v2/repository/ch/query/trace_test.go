package query

import (
	"strings"
	"testing"
)

// ──────────────────────────────────────────────────────────────
// ListTraces 两段式聚合守护
// ──────────────────────────────────────────────────────────────
//
// 历史（2026-08-28）：ListTraces 的过滤条件（service/operation 等）直接写在
// 聚合查询的 WHERE 里，作用在 GROUP BY TraceId 之前 —— 于是从 checkout
// 进入时其他服务的 span 先被剔除，spanCount/serviceCount/rootService
// 全部基于残缺集合计算。实测同一条 trace：过滤后聚合得 1 span / 1 服务，
// 真实为 3 span / 2 服务，且 rootService 被错判为叶子服务。
//
// 正确形态（Jaeger / Tempo 同款）：条件只用于**定位 TraceId 集合**（内层
// 子查询），外层对完整 trace 聚合。本文件把这个结构固化为测试。

// TestListTracesQuery_TwoPhase 断言过滤条件只出现在 TraceId 定位子查询中。
func TestListTracesQuery_TwoPhase(t *testing.T) {
	q := buildListTracesQuery(
		"Timestamp >= now() - INTERVAL 300 SECOND AND ServiceName = ? AND SpanName = ?",
		"ts DESC", 50,
	)

	// 1. 必须是两段式：外层通过 TraceId IN (子查询) 关联
	if !strings.Contains(q, "TraceId IN (") {
		t.Fatalf("ListTraces 必须用 TraceId IN (子查询) 定位，禁止在聚合层直接过滤\nSQL:\n%s", q)
	}

	// 2. 过滤条件（ServiceName）只允许出现一次，且必须在 TraceId IN 子查询
	//    之后 —— 出现两次或出现在子查询之前，都意味着聚合集合被过滤，
	//    spanCount 会再次失真
	if n := strings.Count(q, "ServiceName = ?"); n != 1 {
		t.Errorf("过滤条件应恰好出现一次（在定位子查询中），实际 %d 次\nSQL:\n%s", n, q)
	}
	if strings.Index(q, "ServiceName = ?") < strings.Index(q, "TraceId IN (") {
		t.Errorf("过滤条件出现在聚合层（TraceId IN 之前）—— 聚合的将是残缺 trace\nSQL:\n%s", q)
	}

	// 3. 聚合列完整性：spanCount 与 serviceCount 必须基于完整 trace
	for _, col := range []string{"count() AS spanCount", "count(DISTINCT ServiceName) AS serviceCount"} {
		if !strings.Contains(q, col) {
			t.Errorf("缺少聚合列 %q\nSQL:\n%s", col, q)
		}
	}
}

// TestListTracesQuery_RootCandidates 根由 Go 按 apm.PickRoot 认（与链路详情同一个判法）：
// SQL 给出全部段的 SpanId 与候选（入口段、没有父段的段）的父段，⛔ 不在 SQL 里按最早的入口段认
func TestListTracesQuery_RootCandidates(t *testing.T) {
	q := buildListTracesQuery("Timestamp >= now() - INTERVAL 300 SECOND", "ts DESC", 50)
	for _, want := range []string{"groupArray(SpanId) AS ids", "SpanKind = 'Server' OR ParentSpanId = ''", "AS candParent", operationExpr()} {
		if !strings.Contains(q, want) {
			t.Errorf("缺 %q\nSQL:\n%s", want, q)
		}
	}
	if strings.Contains(q, "argMinIf(") {
		t.Errorf("不按最早的一段认根\nSQL:\n%s", q)
	}
}

// TestListTracesQuery_LimitClamp 排序与 LIMIT 作用于聚合结果（外层）。
func TestListTracesQuery_LimitClamp(t *testing.T) {
	q := buildListTracesQuery("Timestamp >= now() - INTERVAL 60 SECOND", "durationMs DESC", 10)
	// LIMIT 必须在最外层（最后一次出现的 GROUP BY 之后）
	lastGroup := strings.LastIndex(q, "GROUP BY TraceId")
	limitPos := strings.LastIndex(q, "LIMIT 10")
	if limitPos < lastGroup {
		t.Errorf("LIMIT 必须作用于聚合后的结果\nSQL:\n%s", q)
	}
	if !strings.Contains(q, "ORDER BY durationMs DESC") {
		t.Errorf("排序参数未生效\nSQL:\n%s", q)
	}
}

// TestListTracesQuery_DetailsOnlyForPicked 先只按排序用的列挑出前 N 条，再给这 N 条收集明细：
// 时间范围长、请求多的服务有上百万条链路，给每一条都收集明细会用满 ClickHouse 的内存
func TestListTracesQuery_DetailsOnlyForPicked(t *testing.T) {
	for _, orderBy := range []string{"ts DESC", "durationMs DESC"} {
		q := buildListTracesQuery("Timestamp >= now() - INTERVAL 7 DAY AND ServiceName = ?", orderBy, 50)
		details, picked, ok := strings.Cut(q, "WHERE TraceId IN (")
		if !ok {
			t.Fatalf("明细只取挑出来的那几条\nSQL:\n%s", q)
		}
		if !strings.Contains(details, "groupArray(SpanId) AS ids") {
			t.Errorf("明细在外层收集\nSQL:\n%s", q)
		}
		pick, _, _ := strings.Cut(picked, "LIMIT 50")
		if !strings.Contains(pick, "ORDER BY "+orderBy) || strings.Count(q, "LIMIT 50") != 2 {
			t.Errorf("挑的时候就排好序、只留前 50 条\nSQL:\n%s", q)
		}
		for _, heavy := range []string{"groupArray", "Events.", "SpanName", "DISTINCT ServiceName"} {
			if strings.Contains(picked[:strings.LastIndex(picked, "GROUP BY TraceId")], heavy) {
				t.Errorf("挑的时候不收集明细（%s）\nSQL:\n%s", heavy, q)
			}
		}
	}
}

// 状态码条件：具体的码按原值比；一类（如 5xx）比首位且是三位数，不靠把 500、502、503、504 一个个列出来
func TestTraceStatusCondition(t *testing.T) {
	status := httpStatusExpr() // 新旧两种名字都认
	cond, args := traceStatusCondition("503")
	if cond != status+" = ?" || len(args) != 1 || args[0] != "503" {
		t.Errorf("具体的码：%q %v", cond, args)
	}
	cond, args = traceStatusCondition("5xx")
	if !strings.Contains(cond, "startsWith("+status+", ?)") ||
		!strings.Contains(cond, "length("+status+") = 3") || len(args) != 1 || args[0] != "5" {
		t.Errorf("一类：%q %v", cond, args)
	}
}
