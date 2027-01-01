package ownrecords

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/apm"
)

// MCP 入口写进审计的那一行（同一个构造函数）读得回来：工具名、失败类别换成与链路同一套、耗时、结果大小；对话通道记的不算
func TestOwnRecords_ReadsWhatMCPAudits(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	at := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	add := func(ch toolbase.Channel, code string, chars int) {
		entry := toolbase.AuditEntry(toolbase.Caller{Channel: ch, Actor: toolbase.Actor{Name: "svc"}}, toolbase.Call{ClusterID: "c1", Name: "query_logs", Params: `{"q":"x"}`},
			toolbase.AuditRecord{Code: code, Started: at, Duration: 40 * time.Millisecond, ResultChars: chars})
		if err := db.Audit.Create(context.Background(), entry); err != nil {
			t.Fatal(err)
		}
	}
	add(toolbase.ChannelMCP, "", 1200)
	add(toolbase.ChannelMCP, toolbase.CodeFailed, 0)
	add(toolbase.ChannelMCP, toolbase.CodeClusterRequired, 0)
	add(toolbase.ChannelChat, "", 5)
	got, err := NewOwnRecords(db.AIToolStats).MCPToolCalls(context.Background(), model.GenAIOwnQuery{ClusterID: "c1", From: at, To: at.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	want := []model.GenAIMCPCall{
		{Tool: "query_logs", DurationMs: 40, Count: 1, ResultChars: 1200, Sized: 1},
		{Tool: "query_logs", ErrorType: apm.ToolErrorInvalidParams, DurationMs: 40, Count: 1},
		{Tool: "query_logs", ErrorType: apm.ToolErrorOther, DurationMs: 40, Count: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\n应为 %+v", got, want)
	}
}
