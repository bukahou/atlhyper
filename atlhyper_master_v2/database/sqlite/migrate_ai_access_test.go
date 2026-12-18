package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

func upTo(t *testing.T, version int64) *sql.DB {
	t.Helper()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), version); err != nil {
		t.Fatalf("迁到第 %d 版: %v", version, err)
	}
	return db
}

func execAll(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// 第 39 版：AI 对话的工具结果按工具名与参数回填权限、档、稳定键；凭据档（容器日志、ConfigMap 内容）清原文只留占位。
// 夹具：新写法与旧写法（Go 字段名）的行、每一档、认不出的工具、不是 JSON 的行；第 38 版的已有库升级，空库照常能写能读
func TestMigrate_AIMessageAccess(t *testing.T) {
	t.Parallel()
	existing := upTo(t, 38)
	calls := `[{"id":"c1","name":"query_cluster","params":"{\"action\":\"get_logs\",\"kind\":\"Pod\",\"namespace\":\"shop\",\"name\":\"web-1\"}"},` +
		`{"id":"c2","name":"query_logs","params":"{\"service\":\"checkout\"}"},` +
		`{"id":"c3","name":"query_cluster","params":"{\"action\":\"get\",\"kind\":\"ConfigMap\",\"namespace\":\"shop\",\"name\":\"cfg\"}"},` +
		`{"id":"c4","name":"get_cluster_risk","params":"{}"},` +
		`{"id":"c5","name":"retired_tool","params":"{}"},` +
		`{"id":"c6","name":"show_figure","params":"{\"kind\":\"trace\",\"trace_id\":\"0123456789abcdef\"}"},` +
		`{"id":"c7","name":"query_cluster","params":"{\"action\":\"list\",\"kind\":\"ConfigMap\"}"},` +
		`{"id":"c8","name":"query_cluster","params":"{\"action\":\"describe\",\"kind\":\"Pod\",\"namespace\":\"shop\",\"name\":\"web-1\"}"}]`
	legacyCalls := `["不是对象", 7, {"ID":"d1","Name":"query_cluster","Params":"{\"action\":\"get_configmap\",\"kind\":\"ConfigMap\",\"namespace\":\"shop\",\"name\":\"cfg\"}"}]`
	execAll(t, existing,
		`INSERT INTO ai_conversations (id, user_id, cluster_id, title, created_at, updated_at) VALUES (1, 7, 'c1', 't', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO ai_messages (id, conversation_id, role, content, tool_calls, created_at) VALUES
			(1, 1, 'user', '看看 web-1', NULL, '2026-12-01T00:00:00Z'),
			(2, 1, 'assistant', '', '`+calls+`', '2026-12-01T00:00:01Z'),
			(3, 1, 'tool', '{"callId":"c1","name":"query_cluster","content":"DB_PASSWORD=<REDACTED> 容器日志","isError":false}', NULL, '2026-12-01T00:00:02Z'),
			(4, 1, 'tool', '{"callId":"c2","name":"query_logs","content":"日志正文"}', NULL, '2026-12-01T00:00:02Z'),
			(5, 1, 'tool', '{"callId":"c3","name":"query_cluster","content":"data: x","isError":true}', NULL, '2026-12-01T00:00:02Z'),
			(6, 1, 'tool', '{"callId":"c4","name":"get_cluster_risk","content":"风险 12"}', NULL, '2026-12-01T00:00:02Z'),
			(7, 1, 'tool', '{"callId":"c5","name":"retired_tool","content":"旧工具"}', NULL, '2026-12-01T00:00:02Z'),
			(8, 1, 'tool', '{"callId":"c6","name":"show_figure","content":"已放了瀑布图","figure":{"kind":"trace"}}', NULL, '2026-12-01T00:00:02Z'),
			(9, 1, 'tool', '{"callId":"c7","name":"query_cluster","content":"cfg"}', NULL, '2026-12-01T00:00:02Z'),
			(10, 1, 'tool', '{"callId":"c8","name":"query_cluster","content":"Pod 要点"}', NULL, '2026-12-01T00:00:02Z'),
			(11, 1, 'assistant', '回答', NULL, '2026-12-01T00:00:03Z'),
			(12, 1, 'assistant', '', '`+legacyCalls+`', '2026-12-01T00:00:04Z'),
			(13, 1, 'tool', '{"CallID":"d1","Name":"query_cluster","Content":"data: y","IsError":false}', NULL, '2026-12-01T00:00:05Z'),
			(14, 1, 'tool', 'x', NULL, '2026-12-01T00:00:06Z')`,
	)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 38 版升级: %v", err)
	}
	type row struct{ perm, sens, label, withheld, content string }
	want := map[int]row{
		1:  {"", "", "", "", "看看 web-1"},
		2:  {"", "", "", "", ""},
		3:  {"pod.logs.read", "S2", "container_logs", "sensitivity", `{"callId":"c1","name":"query_cluster","content":"","isError":false}`},
		4:  {"logs.read", "S1", "logs", "", `{"callId":"c2","name":"query_logs","content":"日志正文"}`},
		5:  {"secret.read", "S2", "configmap_data", "sensitivity", `{"callId":"c3","name":"query_cluster","content":"","isError":true}`},
		6:  {"aiops.read", "S0", "", "", `{"callId":"c4","name":"get_cluster_risk","content":"风险 12"}`},
		7:  {"secret.read", "S1", "", "", `{"callId":"c5","name":"retired_tool","content":"旧工具"}`},
		8:  {"traces.read", "S1", "traces", "", `{"callId":"c6","name":"show_figure","content":"已放了瀑布图","figure":{"kind":"trace"}}`},
		9:  {"secret.read", "S0", "", "", `{"callId":"c7","name":"query_cluster","content":"cfg"}`},
		10: {"workload.env.read", "S1", "workload_object", "", `{"callId":"c8","name":"query_cluster","content":"Pod 要点"}`},
		11: {"", "", "", "", "回答"},
		13: {"secret.read", "S2", "configmap_data", "sensitivity", `{"callId":"d1","name":"query_cluster","content":"","isError":false}`},
		14: {"secret.read", "S1", "", "", "x"},
	}
	for id, w := range want {
		var got row
		if err := existing.QueryRow(`SELECT view_permission, sensitivity, access_label, withheld_reason, content FROM ai_messages WHERE id = ?`, id).
			Scan(&got.perm, &got.sens, &got.label, &got.withheld, &got.content); err != nil {
			t.Fatalf("行 %d: %v", id, err)
		}
		if id != 2 && id != 12 && got != w {
			t.Errorf("行 %d：\n got %+v\nwant %+v", id, got, w)
		}
	}
	if got := scalar(t, existing, `SELECT tool_calls FROM ai_messages WHERE id = 2`); got != calls {
		t.Error("工具调用（参数）不动")
	}
	if n := scalar(t, existing, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_ai_msg_retention'`); n != "1" {
		t.Error("没有保留期清理用的索引")
	}
	if n := scalar(t, existing, `SELECT COUNT(*) FROM sqlite_temp_master WHERE name = 'ai_msg_access'`); n != "0" {
		t.Error("临时表没删")
	}

	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for name, db := range map[string]*sql.DB{"第 38 版的已有库": existing, "空库": fresh} {
		d := &aiMessageDialect{}
		if _, err := db.Exec(`INSERT OR IGNORE INTO ai_conversations (id, user_id, cluster_id, title, created_at, updated_at) VALUES (1, 7, 'c1', 't', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		q, args := d.Insert(&database.AIMessage{ConversationID: 1, Role: "tool", Content: `{"callId":"n1","name":"query_logs","content":"新"}`,
			ViewPermission: "logs.read", Sensitivity: "S1", AccessLabel: "logs", CreatedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)})
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s：写不进：%v", name, err)
		}
		q, args = d.SelectByConversation(1)
		rows, err := db.Query(q, args...)
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		var last *database.AIMessage
		for rows.Next() {
			if last, err = d.ScanRow(rows); err != nil {
				t.Fatalf("%s：%v", name, err)
			}
		}
		rows.Close()
		if last == nil || last.ViewPermission != "logs.read" || last.Sensitivity != "S1" || last.AccessLabel != "logs" || last.WithheldReason != "" {
			t.Errorf("%s：读回 %+v", name, last)
		}
	}
}

// 调查步骤里每次调用（JSON）
type stepCallJSON struct {
	Tool          string            `json:"tool"`
	Params        string            `json:"params"`
	ResultSummary string            `json:"resultSummary"`
	Issues        []json.RawMessage `json:"issues,omitempty"`
	Access        *struct {
		Permission  string `json:"permission"`
		Sensitivity string `json:"sensitivity"`
	} `json:"access,omitempty"`
	Label    *string `json:"label,omitempty"`
	Withheld *struct {
		Reason string `json:"reason"`
		Label  string `json:"label"`
	} `json:"withheld,omitempty"`
}

type stepRoundJSON struct {
	Round     int            `json:"round"`
	Thinking  string         `json:"thinking"`
	ToolCalls []stepCallJSON `json:"toolCalls"`
}

func readSteps(t *testing.T, db *sql.DB, id int) []stepRoundJSON {
	t.Helper()
	var rounds []stepRoundJSON
	if err := json.Unmarshal([]byte(scalar(t, db, `SELECT investigation_steps FROM ai_reports WHERE id = ?`, id)), &rounds); err != nil {
		t.Fatalf("报告 %d 的步骤不是合法 JSON: %v", id, err)
	}
	return rounds
}

// 第 40 版：调查步骤的每次调用补 access / label，凭据档清摘要、加占位；顺序与其余字段不变；不是数组的不动
func TestMigrate_AIReportStepsWithheld(t *testing.T) {
	t.Parallel()
	existing := upTo(t, 39)
	steps := `[{"round":1,"thinking":"先看日志","toolCalls":[` +
		`{"tool":"query_cluster","params":"{\"action\":\"get_logs\",\"kind\":\"Pod\",\"namespace\":\"shop\",\"name\":\"web-1\"}","resultSummary":"DB_PASSWORD=<REDACTED>"},` +
		`{"tool":"query_logs","params":"{\"service\":\"checkout\"}","resultSummary":"日志正文"},` +
		`{"tool":"get_cluster_risk","params":"{}","resultSummary":"风险 12"}]},` +
		`{"round":2,"thinking":"","toolCalls":[{"tool":"retired_tool","params":"x","resultSummary":"旧"},` +
		`{"tool":"submit_report","params":"{}","resultSummary":"执行失败","issues":[{"field":"summary","category":"schema"}]}]}]`
	insert := `INSERT INTO ai_reports (id, incident_id, cluster_id, role, trigger, investigation_steps, created_at) VALUES (?, 'inc-1', 'c1', 'analysis', 'manual', ?, '2026-12-01T00:00:00Z')`
	mixed := `["不是对象",{"round":1,"toolCalls":["x",{"tool":"query_logs","params":"{}","resultSummary":"r"}]}]`
	for id, s := range map[int]any{1: steps, 2: "", 3: "x", 4: "[]", 5: nil, 6: `[{"round":1,"toolCalls":null}]`, 7: mixed} {
		if _, err := existing.Exec(insert, id, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 39 版升级: %v", err)
	}
	rounds := readSteps(t, existing, 1)
	if len(rounds) != 2 || rounds[0].Round != 1 || rounds[0].Thinking != "先看日志" || len(rounds[0].ToolCalls) != 3 || len(rounds[1].ToolCalls) != 2 {
		t.Fatalf("结构变了：%+v", rounds)
	}
	type want struct{ tool, perm, sens, label, summary, withheld string }
	wants := []want{
		{"query_cluster", "pod.logs.read", "S2", "container_logs", "", "sensitivity"},
		{"query_logs", "logs.read", "S1", "logs", "日志正文", ""},
		{"get_cluster_risk", "aiops.read", "S0", "", "风险 12", ""},
		{"retired_tool", "secret.read", "S1", "", "旧", ""},
		{"submit_report", "", "S0", "", "执行失败", ""},
	}
	got := append(rounds[0].ToolCalls, rounds[1].ToolCalls...)
	for i, w := range wants {
		c := got[i]
		g := want{tool: c.Tool, summary: c.ResultSummary}
		if c.Access != nil {
			g.perm, g.sens = c.Access.Permission, c.Access.Sensitivity
		}
		if c.Label != nil {
			g.label = *c.Label
		}
		if c.Withheld != nil {
			g.withheld = c.Withheld.Reason
			if c.Withheld.Label != w.label {
				t.Errorf("第 %d 次调用的占位键 %q", i+1, c.Withheld.Label)
			}
		}
		if g != w || c.Access == nil || c.Label == nil {
			t.Errorf("第 %d 次调用：\n got %+v\nwant %+v", i+1, g, w)
		}
	}
	if len(got[4].Issues) != 1 || got[0].Params == "" {
		t.Error("其余字段不动")
	}
	for id, wantRaw := range map[int]string{2: "", 3: "x", 4: "[]", 6: `[{"round":1,"toolCalls":null}]`} {
		if g := scalar(t, existing, `SELECT investigation_steps FROM ai_reports WHERE id = ?`, id); g != wantRaw {
			t.Errorf("报告 %d 不该动：%q", id, g)
		}
	}
	// 数组里混着不是对象的元素：原样留下，对象照样补
	if got := scalar(t, existing, `SELECT investigation_steps FROM ai_reports WHERE id = 7`); got !=
		`["不是对象",{"round":1,"toolCalls":["x",{"tool":"query_logs","params":"{}","resultSummary":"r","access":{"permission":"logs.read","sensitivity":"S1"},"label":"logs"}]}]` {
		t.Errorf("混着非对象的：%s", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
}

// 第 41 版：指令历史记下发者；第 40 版的已有库升级后旧行为空串，新旧库都能写能读
func TestMigrate_CommandHistoryIssuer(t *testing.T) {
	t.Parallel()
	existing := upTo(t, 40)
	execAll(t, existing, `INSERT INTO command_history (command_id, cluster_id, source, user_id, action, status, created_at) VALUES ('cmd-old', 'c1', 'ai', 0, 'dynamic', 'success', '2026-12-01T00:00:00Z')`)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 40 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT issuer FROM command_history WHERE command_id = 'cmd-old'`); got != "" {
		t.Errorf("旧行应为空串：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	d := &commandDialect{}
	for name, db := range map[string]*sql.DB{"第 40 版的已有库": existing, "空库": fresh} {
		q, args := d.Insert(&database.CommandHistory{CommandID: "cmd-new", ClusterID: "c1", Source: "ai", UserID: 7, Issuer: "chat:conv:42:user:7",
			Action: "dynamic", Status: "pending", CreatedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)})
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s：写不进：%v", name, err)
		}
		q, args = d.SelectByCommandID("cmd-new")
		rows, err := db.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		rows.Next()
		got, err := d.ScanRow(rows)
		rows.Close()
		if err != nil || got.Issuer != "chat:conv:42:user:7" || got.UserID != 7 {
			t.Errorf("%s：读回 %+v %v", name, got, err)
		}
	}
}

// 保留期清理：早于界限的内容档工具结果清原文（连同图）、标「已过保留期」，行保留；形状档、凭据档占位、界限之后的不动；
// 调查步骤里内容档的摘要清空加占位，其余原样；清过的不再算（再跑一次 0 行）
func TestClearAIContentBefore(t *testing.T) {
	db := openTestDB(t)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	execAll(t, db,
		`INSERT INTO ai_conversations (id, user_id, cluster_id, title, created_at, updated_at) VALUES (1, 7, 'c1', 't', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z')`,
		`INSERT INTO ai_messages (id, conversation_id, role, content, created_at, view_permission, sensitivity, access_label, withheld_reason) VALUES
			(1, 1, 'tool', '{"callId":"a","name":"query_logs","content":"旧日志","figure":{"kind":"trace"}}', '2026-11-01T00:00:00Z', 'logs.read', 'S1', 'logs', ''),
			(2, 1, 'tool', '{"callId":"b","name":"get_cluster_risk","content":"风险"}', '2026-11-01T00:00:00Z', 'aiops.read', 'S0', '', ''),
			(3, 1, 'tool', '{"callId":"c","name":"query_logs","content":"新日志"}', '2026-12-05T00:00:00Z', 'logs.read', 'S1', 'logs', ''),
			(4, 1, 'tool', '{"callId":"d","name":"query_cluster","content":""}', '2026-11-01T00:00:00Z', 'pod.logs.read', 'S2', 'container_logs', 'sensitivity'),
			(5, 1, 'assistant', '回答', '2026-11-01T00:00:00Z', '', '', '', '')`,
	)
	cutoff := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	q, args := (&aiMessageDialect{}).ClearToolContentBefore(cutoff)
	res, err := db.Exec(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Errorf("清了 %d 行，want 1", n)
	}
	if got := scalar(t, db, `SELECT content || '|' || withheld_reason FROM ai_messages WHERE id = 1`); got != `{"callId":"a","name":"query_logs","content":"","isError":false}|expired` {
		t.Errorf("内容档：%s", got)
	}
	for id, want := range map[int]string{2: "风险", 3: "新日志"} {
		var c string
		_ = db.QueryRow(`SELECT json_extract(content, '$.content') FROM ai_messages WHERE id = ?`, id).Scan(&c)
		if c != want {
			t.Errorf("行 %d 不该动：%q", id, c)
		}
	}
	if res, _ := db.Exec(q, args...); res != nil {
		if n, _ := res.RowsAffected(); n != 0 {
			t.Errorf("清过的不再算：%d", n)
		}
	}

	steps := `[{"round":1,"thinking":"t","toolCalls":[` +
		`{"tool":"query_logs","params":"{}","resultSummary":"日志","access":{"permission":"logs.read","sensitivity":"S1"},"label":"logs"},` +
		`{"tool":"get_cluster_risk","params":"{}","resultSummary":"风险","access":{"permission":"aiops.read","sensitivity":"S0"},"label":""},` +
		`{"tool":"query_cluster","params":"{}","resultSummary":"","access":{"permission":"pod.logs.read","sensitivity":"S2"},"label":"container_logs","withheld":{"reason":"sensitivity","label":"container_logs"}}]}]`
	insert := `INSERT INTO ai_reports (id, cluster_id, role, trigger, investigation_steps, created_at) VALUES (?, 'c1', 'analysis', 'manual', ?, ?)`
	execAll(t, db)
	for _, r := range []struct {
		id    int
		steps string
		at    string
	}{{1, steps, "2026-11-01T00:00:00Z"}, {2, steps, "2026-12-05T00:00:00Z"}, {3, "x", "2026-11-01T00:00:00Z"}} {
		if _, err := db.Exec(insert, r.id, r.steps, r.at); err != nil {
			t.Fatal(err)
		}
	}
	q, args = (&aiReportDialect{}).ClearStepContentBefore(cutoff)
	res, err = db.Exec(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Errorf("改了 %d 份报告，want 1", n)
	}
	rounds := readSteps(t, db, 1)
	calls := rounds[0].ToolCalls
	if calls[0].ResultSummary != "" || calls[0].Withheld == nil || calls[0].Withheld.Reason != "expired" || calls[0].Withheld.Label != "logs" {
		t.Errorf("内容档：%+v", calls[0])
	}
	if calls[1].ResultSummary != "风险" || calls[1].Withheld != nil || calls[2].Withheld.Reason != "sensitivity" || rounds[0].Thinking != "t" {
		t.Errorf("其余不动：%+v", rounds)
	}
	if !reflect.DeepEqual(readSteps(t, db, 2)[0].ToolCalls[0].ResultSummary, "日志") {
		t.Error("界限之后的不动")
	}
	if res, _ := db.Exec(q, args...); res != nil {
		if n, _ := res.RowsAffected(); n != 0 {
			t.Errorf("清过的不再算：%d", n)
		}
	}
}
