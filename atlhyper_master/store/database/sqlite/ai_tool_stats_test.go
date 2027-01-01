package sqlite_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

var statsAt = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)

func openStatsDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

// 审计里的工具调用按工具、结果、耗时合起来：时间范围外的、别的入口的、别的集群的不算；没带集群的、调用说明被截断的照数，
// 被截断的与改版前的行没有结果大小（不当成 0 个字符）
func TestCountToolCalls(t *testing.T) {
	db := openStatsDB(t)
	add := func(tool, code, body string, ms int64, at time.Time, source string) {
		if err := db.Audit.Create(context.Background(), &database.AuditLog{Timestamp: at, Username: "svc", Source: source, Action: "execute", Resource: "mcp_tool",
			Method: "MCP", Path: "tools/call/" + tool, RequestBody: body, StatusCode: 200, Success: code == "", ErrorMessage: code, DurationMs: ms}); err != nil {
			t.Fatal(err)
		}
	}
	add("query_logs", "", `{"channel":"mcp","cluster":"c1","resultChars":100}`, 40, statsAt, "mcp")
	add("query_logs", "", `{"channel":"mcp","cluster":"c1","resultChars":300}`, 40, statsAt.Add(time.Minute), "mcp")
	add("query_logs", "", `{"channel":"mcp","cluster":"c1"}`, 40, statsAt.Add(time.Minute), "mcp")
	add("query_logs", "invalid_params", `{"channel":"mcp","cluster":"c1","arguments":{"q":"`+strings.Repeat("x", 10)+`…`, 2, statsAt, "mcp") // 截断过，不是完整的 JSON
	add("list_clusters", "", `{"channel":"mcp"}`, 1, statsAt, "mcp")
	add("query_logs", "", `{"channel":"mcp","cluster":"c2","resultChars":9}`, 40, statsAt, "mcp")
	add("query_logs", "", `{"channel":"mcp","cluster":"c1","resultChars":9}`, 40, statsAt.Add(-time.Second), "mcp")
	add("query_logs", "", `{"channel":"mcp","cluster":"c1","resultChars":9}`, 40, statsAt.Add(time.Hour), "mcp")
	add("query_logs", "", `{"channel":"chat","cluster":"c1","resultChars":9}`, 40, statsAt, "ai")
	got, err := db.AIToolStats.CountToolCalls(context.Background(), database.AuditToolCallQuery{Source: "mcp", Resource: "mcp_tool", ClusterID: "c1", Since: statsAt, Until: statsAt.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	want := []database.AuditToolCallCount{
		{Path: "tools/call/list_clusters", DurationMs: 1, Count: 1},
		{Path: "tools/call/query_logs", DurationMs: 40, Count: 3, ResultChars: 400, Sized: 2},
		{Path: "tools/call/query_logs", Code: "invalid_params", DurationMs: 2, Count: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\n应为 %+v", got, want)
	}
}

// 沿用上一份结论的次数与 token：只数这一种原因、这个集群、这段时间的
func TestSumReusedConclusions(t *testing.T) {
	db := openStatsDB(t)
	ctx := context.Background()
	for id, cluster := range map[string]string{"inc-1": "c1", "inc-2": "c2"} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: cluster, State: "incident", Severity: "high", Subject: "shop/service/web", StartedAt: statsAt, CreatedAt: statsAt}); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, detail string, at time.Time) {
		if err := db.AIOpsIncident.AddTimeline(ctx, &database.AIOpsIncidentTimeline{IncidentID: id, Timestamp: at, EventType: "investigation_skipped", Detail: detail}); err != nil {
			t.Fatal(err)
		}
	}
	add("inc-1", `{"reason":"fresh_conclusion","lastTokens":66000}`, statsAt)
	add("inc-1", `{"reason":"fresh_conclusion"}`, statsAt.Add(time.Minute)) // 上一份没记下用量
	add("inc-1", `{"reason":"interval"}`, statsAt)
	add("inc-1", `{"reason":"fresh_conclusion","lastTokens":1}`, statsAt.Add(-time.Minute))
	add("inc-2", `{"reason":"fresh_conclusion","lastTokens":5}`, statsAt)
	got, err := db.AIToolStats.SumReusedConclusions(ctx, "c1", "investigation_skipped", "fresh_conclusion", statsAt, statsAt.Add(time.Hour))
	if err != nil || got != (database.ReusedConclusions{Count: 2, Tokens: 66000}) {
		t.Errorf("%+v %v", got, err)
	}
	if none, err := db.AIToolStats.SumReusedConclusions(ctx, "c3", "investigation_skipped", "fresh_conclusion", statsAt, statsAt.Add(time.Hour)); err != nil || none.Count != 0 {
		t.Errorf("没有时是 0：%+v %v", none, err)
	}
}
