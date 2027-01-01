package toolbase

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

type memAudit struct {
	mu   sync.Mutex
	rows []*database.AuditLog
	err  error
}

func (a *memAudit) Create(_ context.Context, e *database.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	a.rows = append(a.rows, e)
	return nil
}

type readParams struct {
	Action string `json:"action" jsonschema:"动作"`
	Name   string `json:"name,omitempty" jsonschema:"对象"`
}

// fakeTools 三档各一种用法的读工具（经「Agent」时记下下发者），外加一个形状档工具、一个写工具、一个带图的工具
func fakeTools(t *testing.T, seen *[]*toolkit.Invocation) *toolkit.Registry {
	t.Helper()
	reg := toolkit.NewRegistry()
	reg.Register(
		toolkit.MustDefine(toolkit.Spec[readParams]{
			Name: "read", Description: "读", Permission: "base.read",
			Cases: []toolkit.AccessCase{
				{When: map[string]string{"action": "secret"}, Access: toolkit.Access{Permission: "secret.read", Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelContainerLogs},
				{When: map[string]string{"action": "content"}, Access: toolkit.Access{Permission: "content.read", Sensitivity: toolkit.S1Content}, Label: toolkit.LabelLogs},
				{When: map[string]string{"action": "shape"}, Access: toolkit.Access{Permission: "base.read", Sensitivity: toolkit.S0Shape}},
			},
			Refine: func(s *jsonschema.Schema) { s.Properties["action"].Enum = []any{"secret", "content", "shape"} },
			Refs: func(p readParams) []toolkit.Ref {
				if p.Name == "" {
					return nil
				}
				return []toolkit.Ref{{Kind: toolkit.RefPod, Namespace: "shop", Name: p.Name}}
			},
			Handler: func(ctx context.Context, clusterID string, p readParams) (string, error) {
				inv, ok := toolkit.InvocationFrom(ctx)
				if !ok {
					return "", errors.New("没有下发者")
				}
				inv.RecordCommand("cmd-" + p.Action)
				*seen = append(*seen, inv)
				return "原文：" + p.Action + "@" + clusterID, nil
			},
		}),
		toolkit.MustDefine(toolkit.Spec[struct{}]{
			Name: "writer", Description: "写", Permission: "base.read", Sensitivity: toolkit.S0Shape, Effect: toolkit.EffectWrite,
			Handler: func(context.Context, string, struct{}) (string, error) { return "写了", nil },
		}),
		toolkit.MustDefine(toolkit.Spec[struct{}]{
			Name: "draw", Description: "画", Permission: "base.read", Sensitivity: toolkit.S0Shape,
			Handler: func(context.Context, string, struct{}) (string, error) {
				return toolkit.WithFigure("已放了一张图", map[string]any{"kind": "series"})
			},
		}),
	)
	return reg
}

func allowAll(string) bool { return true }

var (
	user7     = UserActor(7, "alice", 1)
	chatAlice = Caller{Actor: user7, Channel: ChannelChat, Allow: allowAll, Via: ViaConversation(42)}
	fixedNow  = time.Date(2026, 12, 6, 1, 2, 3, 0, time.UTC)
)

func newBase(t *testing.T, audit *memAudit, seen *[]*toolkit.Invocation) Base {
	t.Helper()
	b, err := NewToolBase(fakeTools(t, seen), audit, Options{ContentRetention: 30 * 24 * time.Hour, Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 对话里读内容档：审计记一行（谁、经由哪个对话、哪个工具、对象、权限与档、下发的指令；⛔ 不记输出）
func TestInvokeAuditsS1InChat(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	res, err := b.Invoke(context.Background(), chatAlice, Call{ClusterID: "c1", CallID: "call_1", Name: "read", Params: `{"action":"content","name":"web-1"}`})
	if err != nil {
		t.Fatal(err)
	}
	if res.ForModel != "原文：content@c1" {
		t.Errorf("给模型的：%q", res.ForModel)
	}
	if len(audit.rows) != 1 {
		t.Fatalf("审计 %d 行", len(audit.rows))
	}
	row := audit.rows[0]
	var body map[string]any
	_ = json.Unmarshal([]byte(row.RequestBody), &body)
	access, _ := body["access"].(map[string]any)
	checks := map[string][2]any{
		"Source":      {row.Source, "ai"},
		"Action":      {row.Action, "read"},
		"Resource":    {row.Resource, "ai_tool"},
		"Method":      {row.Method, "AI"},
		"Path":        {row.Path, "tools/call/read"},
		"UserID":      {row.UserID, int64(7)},
		"Username":    {row.Username, "alice"},
		"Role":        {row.Role, 1},
		"StatusCode":  {row.StatusCode, 200},
		"Success":     {row.Success, true},
		"CommandID":   {row.CommandID, "cmd-content"},
		"channel":     {body["channel"], "chat"},
		"via":         {body["via"], "conv:42"},
		"cluster":     {body["cluster"], "c1"},
		"permission":  {access["permission"], "content.read"},
		"sensitivity": {access["sensitivity"], "S1"},
		"label":       {body["label"], "logs"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %v, want %v", name, c[0], c[1])
		}
	}
	if row.Target == nil || row.Target.Kind != "pod" || row.Target.Namespace != "shop" || row.Target.Name != "web-1" {
		t.Errorf("对象：%+v", row.Target)
	}
	if !row.Timestamp.Equal(fixedNow) {
		t.Errorf("时间：%v", row.Timestamp)
	}
	if strings.Contains(row.RequestBody, "原文") {
		t.Errorf("审计不记工具输出：%s", row.RequestBody)
	}
}

// 对话里读形状档：不记审计（与页面 0 级读不记一致）；MCP 每次都记
func TestNoAuditForS0InChat(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	for _, ch := range []Channel{ChannelChat, ChannelAnalysis, ChannelPostmortem} {
		if _, err := b.Invoke(context.Background(), Caller{Actor: user7, Channel: ch, Allow: allowAll}, Call{Name: "read", Params: `{"action":"shape"}`}); err != nil {
			t.Fatal(err)
		}
	}
	if len(audit.rows) != 0 {
		t.Errorf("形状档不记审计，实际 %d 行", len(audit.rows))
	}
	mcp := Caller{Actor: Actor{Kind: ActorServiceAccount, UserID: 9, Name: "chatbot", Level: 0}, Channel: ChannelMCP, Allow: allowAll, Via: ViaToken(3),
		Origin: Origin{IP: "203.0.113.5", UserAgent: "mcp-client"}}
	if _, err := b.Invoke(context.Background(), mcp, Call{ClusterID: "c1", Name: "read", Params: `{"action":"shape"}`}); err != nil {
		t.Fatal(err)
	}
	if len(audit.rows) != 1 {
		t.Fatalf("MCP 每次都记，实际 %d 行", len(audit.rows))
	}
	row := audit.rows[0]
	if row.Source != "mcp" || row.Action != "execute" || row.Resource != "mcp_tool" || row.Method != "MCP" || row.IP != "203.0.113.5" || row.UserAgent != "mcp-client" || row.UserID != 9 {
		t.Errorf("MCP 的审计行：%+v", row)
	}
}

// 被拒的尝试（权限不够）也记一行、不执行；写审计失败不改变调用结果
func TestAuditWithheldAttempt(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	noContent := chatAlice
	noContent.Allow = func(p string) bool { return p != "content.read" }
	_, err := b.Invoke(context.Background(), noContent, Call{Name: "read", Params: `{"action":"content","name":"web-1"}`})
	if !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Fatalf("err = %v", err)
	}
	if len(seen) != 0 {
		t.Error("权限不够不应执行")
	}
	if len(audit.rows) != 1 || audit.rows[0].Success || audit.rows[0].StatusCode != 403 || audit.rows[0].ErrorMessage != CodePermissionDenied {
		t.Fatalf("被拒的审计行：%+v", audit.rows)
	}

	// 没有权限判断：一律拒绝、记下
	nilAllow := chatAlice
	nilAllow.Allow = nil
	if _, err := b.Invoke(context.Background(), nilAllow, Call{Name: "read", Params: `{"action":"shape"}`}); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("allow 为 nil：%v", err)
	}

	broken := &memAudit{err: errors.New("disk full")}
	b2 := newBase(t, broken, &seen)
	if _, err := b2.Invoke(context.Background(), chatAlice, Call{Name: "read", Params: `{"action":"content"}`}); err != nil {
		t.Errorf("写审计失败不改变调用结果：%v", err)
	}
}

// 下发者：四种场景各按固定格式（随指令给 Agent、存进历史），历史来源对话 / 分析 / 复盘是 ai、MCP 是 mcp
func TestCommandIssuerPerChannel(t *testing.T) {
	cases := []struct {
		name    string
		caller  Caller
		issuer  string
		userID  int64
		history string
	}{
		{"对话", Caller{Actor: user7, Channel: ChannelChat, Via: ViaConversation(42)}, "chat:conv:42:user:7", 7, "ai"},
		{"手动深度分析", Caller{Actor: UserActor(5, "bob", 2), Channel: ChannelAnalysis, Via: ViaIncident("inc-1")}, "analysis:incident:inc-1:user:5", 5, "ai"},
		{"手动复盘", Caller{Actor: UserActor(5, "bob", 2), Channel: ChannelPostmortem, Via: ViaIncident("inc-1")}, "postmortem:incident:inc-1:user:5", 5, "ai"},
		{"自动深度分析", Caller{Actor: SystemActor(2), Channel: ChannelAnalysis, Via: ViaIncident("inc-2")}, "analysis:incident:inc-2:system", 0, "ai"},
		{"MCP", Caller{Actor: Actor{Kind: ActorServiceAccount, UserID: 9, Name: "chatbot"}, Channel: ChannelMCP, Via: ViaToken(3)}, "mcp:token:3:service_account:9", 9, "mcp"},
	}
	for _, c := range cases {
		audit, seen := &memAudit{}, []*toolkit.Invocation{}
		b := newBase(t, audit, &seen)
		c.caller.Allow = allowAll
		if _, err := b.Invoke(context.Background(), c.caller, Call{Name: "read", Params: `{"action":"shape"}`}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(seen) != 1 || seen[0].Issuer != c.issuer || seen[0].UserID != c.userID || seen[0].HistorySource != c.history {
			t.Errorf("%s：%+v", c.name, seen)
		}
	}
	if got := UserActor(0, "", 2); got.Kind != ActorSystem || got.Name != SystemName || got.Level != 2 {
		t.Errorf("没识别出发起人按 AtlHyper 自己记：%+v", got)
	}
}

// 凭据档：四个通道都不执行（不交给 AI，带要的权限与档）；留存规则照档写全：凭据档只存占位、内容档到期清、形状档随对话
func TestRetentionByLevel(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	_, err := b.Invoke(context.Background(), chatAlice, Call{Name: "read", Params: `{"action":"secret"}`})
	var held *WithheldError
	if !errors.As(err, &held) || held.Reason != WithheldCeiling || held.Access.Sensitivity != toolkit.S2Credential || len(seen) != 0 {
		t.Fatalf("凭据档不执行：%v（执行了 %d 次）", err, len(seen))
	}
	if len(audit.rows) != 1 {
		t.Errorf("被拦下的调用要记审计")
	}
	// 留存规则（通道放行凭据档时）：只存占位，原因是「不保存」
	if keep := retentionFor(channels[ChannelChat], toolkit.S2Credential, toolkit.LabelConfigMapData, time.Hour); keep.Store {
		t.Error("凭据档不存原文")
	}
	// 容器日志是内容档，但正文只交给同步等待方：各通道都只存占位；别的内容档照存、到期清（阳性对照）
	for _, ch := range []Channel{ChannelChat, ChannelAnalysis, ChannelPostmortem, ChannelMCP} {
		if keep := retentionFor(channels[ch], toolkit.S1Content, toolkit.LabelContainerLogs, time.Hour); keep.Store {
			t.Errorf("%s：容器日志的正文不落库：%+v", ch, keep)
		}
	}
	if keep := retentionFor(channels[ChannelChat], toolkit.S1Content, toolkit.LabelLogs, time.Hour); !keep.Store || keep.Expires != time.Hour {
		t.Errorf("日志正文照存、到期清：%+v", keep)
	}
	stored := (&Result{Access: toolkit.Access{Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelContainerLogs}).Stored(fixedNow)
	if stored.Content != "" || stored.Withheld == nil || stored.Withheld.Reason != WithheldSensitivity || stored.Withheld.Label != toolkit.LabelContainerLogs {
		t.Errorf("凭据档只存占位：%+v", stored)
	}
	res, _ := b.Invoke(context.Background(), chatAlice, Call{Name: "read", Params: `{"action":"content"}`})
	if !res.Keep.Store || res.Keep.Expires != 30*24*time.Hour {
		t.Errorf("内容档：%+v", res.Keep)
	}
	res, _ = b.Invoke(context.Background(), chatAlice, Call{Name: "read", Params: `{"action":"shape"}`})
	if !res.Keep.Store || res.Keep.Expires != 0 {
		t.Errorf("形状档：%+v", res.Keep)
	}
	mcp := Caller{Actor: Actor{Kind: ActorServiceAccount, UserID: 9}, Channel: ChannelMCP, Allow: allowAll}
	res, _ = b.Invoke(context.Background(), mcp, Call{Name: "read", Params: `{"action":"shape"}`})
	if res.Keep.Store {
		t.Error("MCP 不落库")
	}
}

// 没登记的通道：上限按形状档（内容档以上不执行）、不放行写、不存、照记审计
func TestUnknownChannelFailsClosed(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	odd := Caller{Actor: user7, Channel: "elsewhere", Allow: allowAll}
	_, err := b.Invoke(context.Background(), odd, Call{Name: "read", Params: `{"action":"content"}`})
	var w *WithheldError
	if !errors.As(err, &w) || !errors.Is(err, ErrWithheld) || w.Reason != WithheldCeiling || w.Label != toolkit.LabelLogs || len(seen) != 0 {
		t.Fatalf("内容档应被拦：%v（执行了 %d 次）", err, len(seen))
	}
	if len(audit.rows) != 1 || audit.rows[0].ErrorMessage != CodeWithheld {
		t.Errorf("被拦也记：%+v", audit.rows)
	}
	res, err := b.Invoke(context.Background(), odd, Call{Name: "read", Params: `{"action":"shape"}`})
	if err != nil || res.Keep.Store {
		t.Errorf("形状档照给但不存：%v %+v", err, res)
	}
	if _, err := b.Invoke(context.Background(), odd, Call{Name: "writer", Params: `{}`}); !errors.Is(err, toolkit.ErrUnknownTool) {
		t.Errorf("写工具：%v", err)
	}
	names := defNames(b.Definitions(odd))
	if names != "read,draw" {
		t.Errorf("清单：%s（read 至少有一种形状档用法时照样在；写工具不在）", names)
	}
}

// 分析、复盘、MCP 只给只读工具：写工具不在清单里，调用按没注册拒绝；对话里有
func TestReadOnlyChannels(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	for _, ch := range []Channel{ChannelAnalysis, ChannelPostmortem, ChannelMCP} {
		c := Caller{Actor: user7, Channel: ch, Allow: allowAll}
		if got := defNames(b.Definitions(c)); got != "read,draw" {
			t.Errorf("%s 的清单：%s", ch, got)
		}
		if _, err := b.Invoke(context.Background(), c, Call{Name: "writer", Params: `{}`}); !errors.Is(err, toolkit.ErrUnknownTool) {
			t.Errorf("%s 调写工具：%v", ch, err)
		}
	}
	if got := defNames(b.Definitions(chatAlice)); got != "read,writer,draw" {
		t.Errorf("对话的清单：%s", got)
	}
	if b.Definitions(Caller{Channel: ChannelChat}) != nil {
		t.Error("没有权限判断时一个也不给")
	}
	noBase := chatAlice
	noBase.Allow = func(p string) bool { return p != "base.read" }
	if got := defNames(b.Definitions(noBase)); got != "" {
		t.Errorf("看不见的不给：%s", got)
	}
}

// 带图的结果拆开：图给页面，模型只拿到那一句；超过上限截断并标出
func TestInvokeSplitsFigureAndTruncates(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	res, err := b.Invoke(context.Background(), chatAlice, Call{Name: "draw", Params: `{}`})
	if err != nil || res.ForModel != "已放了一张图" || len(res.Figure) == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	limited := chatAlice
	limited.ResultLimit = 3
	res, _ = b.Invoke(context.Background(), limited, Call{Name: "read", Params: `{"action":"shape"}`})
	if !res.Truncated || !strings.HasPrefix(res.ForModel, "原文：") || len([]rune(res.ForModel)) > 3+len([]rune("…(已截断)")) {
		t.Errorf("截断：%+v", res)
	}
}

func defNames(defs []llm.ToolDefinition) string {
	names := make([]string, len(defs))
	for i, d := range defs {
		names[i] = d.Name
	}
	return strings.Join(names, ",")
}

// 分析通道里没写对象的调用（如按链路编号查日志）：审计的对象记成分析的那起事件；写了对象的照记它自己的
func TestInvokeAuditTargetFallsBackToSessionSubject(t *testing.T) {
	audit, seen := &memAudit{}, []*toolkit.Invocation{}
	b := newBase(t, audit, &seen)
	analysis := Caller{Actor: SystemActor(2), Channel: ChannelAnalysis, Allow: allowAll, Via: ViaIncident("inc-1"),
		About: &toolkit.Ref{Kind: toolkit.RefIncident, Name: "inc-1"}}
	for _, params := range []string{`{"action":"content"}`, `{"action":"content","name":"web-1"}`} {
		if _, err := b.Invoke(context.Background(), analysis, Call{ClusterID: "c1", Name: "read", Params: params}); err != nil {
			t.Fatal(err)
		}
	}
	if len(audit.rows) != 2 {
		t.Fatalf("审计 %d 行", len(audit.rows))
	}
	if got := audit.rows[0].Target; got == nil || got.Kind != toolkit.RefIncident || got.Name != "inc-1" {
		t.Errorf("没写对象：记成分析的事件：%+v", got)
	}
	if got := audit.rows[1].Target; got == nil || got.Kind != toolkit.RefPod || got.Name != "web-1" {
		t.Errorf("写了对象：记它自己的：%+v", got)
	}
	if _, err := b.Invoke(context.Background(), chatAlice, Call{ClusterID: "c1", Name: "read", Params: `{"action":"content"}`}); err != nil {
		t.Fatal(err)
	}
	if got := audit.rows[2].Target; got != nil {
		t.Errorf("对话没有会话对象：照旧不记：%+v", got)
	}
}
