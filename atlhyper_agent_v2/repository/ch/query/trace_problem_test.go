package query

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/command"
)

// 只要出错的：条件只用来找出链路，明细照样按整条算；不选服务也能按环境筛
func TestListProblemTraces_Failed(t *testing.T) {
	c := newSQLCapture(t)
	env := "prod"
	_, _ = (&traceRepository{client: c}).ListProblemTraces(context.Background(), command.QueryTracesParams{Env: &env, TraceProblemParams: command.TraceProblemParams{Problem: command.TraceProblemFailed}}, 100, 15*time.Minute)
	if len(c.queries) != 1 {
		t.Fatalf("%d 条查询", len(c.queries))
	}
	q := c.queries[0]
	inner := q[strings.Index(q, "SELECT DISTINCT TraceId"):strings.Index(q, "GROUP BY TraceId")]
	if !strings.Contains(inner, "StatusCode = 'Error'") || !strings.Contains(inner, envExpr("")+" = ?") || strings.Contains(inner, "ServiceName = ?") {
		t.Errorf("找链路的条件：%s", inner)
	}
	if strings.Count(q, "ORDER BY onlyClientErrors, durationMs DESC") != 2 || strings.Count(q, onlyClientErrorsCol) != 2 || !strings.Contains(q, "LIMIT 100") {
		t.Errorf("服务端的错在前、调用方的问题在后，各自慢的在前，最多 100 条：%s", q)
	}
}

// 比平时慢的：每个服务各有一条线，只看它收到请求的那一段；先用最低的那条线筛掉绝大多数
func TestListProblemTraces_Slow(t *testing.T) {
	c := newSQLCapture(t)
	_, _ = (&traceRepository{client: c}).ListProblemTraces(context.Background(), command.QueryTracesParams{TraceProblemParams: command.TraceProblemParams{Problem: command.TraceProblemSlow,
		SlowOver: []command.TraceSlowLine{{Service: "checkout", Namespace: "shop", Env: "prod", Ms: 300}, {Service: "web", Namespace: "shop", Env: "prod", Ms: 120}}}}, 100, time.Hour)
	q := c.queries[0]
	inner := q[strings.Index(q, "SELECT DISTINCT TraceId"):strings.Index(q, "GROUP BY TraceId")]
	if !strings.Contains(inner, "SpanKind = 'Server'") || strings.Count(inner, "ServiceName = ?") != 2 || strings.Count(inner, "Duration >= ?") != 3 {
		t.Errorf("找链路的条件：%s", inner)
	}
	if strings.Count(q, onlyClientErrorsCol) != 1 {
		t.Errorf("不按类别排时，挑前几条的那一步不算类别：%s", q)
	}
}
