package agentsdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// fakeBus 按顺序吐出预置的指令，吐完后返回 nil（相当于长轮询超时）；记录收到的确认
type fakeBus struct {
	queue []*command.Command
	acked map[string]*command.Result
}

func (b *fakeBus) WaitCommand(context.Context, string, string, time.Duration) (*command.Command, error) {
	if len(b.queue) == 0 {
		return nil, nil
	}
	cmd := b.queue[0]
	b.queue = b.queue[1:]
	return cmd, nil
}

func (b *fakeBus) ReturnCommand(_, _ string, cmd *command.Command) error {
	b.queue = append([]*command.Command{cmd}, b.queue...)
	return nil
}

func (b *fakeBus) WithdrawCommand(string) {}

func (b *fakeBus) Tracked(string) (string, bool) { return command.ActionRestart, true }

func (b *fakeBus) AckCommand(_, cmdID string, result *command.Result) (*command.Result, error) {
	if b.acked == nil {
		b.acked = map[string]*command.Result{}
	}
	b.acked[cmdID] = result
	return result, nil
}

func pollCommands(t *testing.T, s *Server) CommandResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleCommands(rec, httptest.NewRequest(http.MethodGet, "/agent/commands?cluster_id=c1&topic=ops", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp CommandResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

// Agent 离线期间积压的指令，恢复连接后不得再下发执行：过期的直接判失败，下发后面仍有效的。
func TestHandleCommands_ExpiredCommandIsNotDelivered(t *testing.T) {
	now := time.Now()
	stale := &command.Command{ID: "stale", Action: command.ActionRestart, CreatedAt: now.Add(-3 * time.Hour)}
	fresh := &command.Command{ID: "fresh", Action: command.ActionRestart, CreatedAt: now.Add(-2 * time.Second)}
	bus := &fakeBus{queue: []*command.Command{stale, fresh}}
	repo := &fakeCmdRepo{row: &database.CommandHistory{CommandID: "stale", Action: command.ActionRestart, CreatedAt: stale.CreatedAt}, known: []string{"fresh"}}
	s := &Server{bus: bus, cmdRepo: repo, timeout: time.Second}

	resp := pollCommands(t, s)

	if !resp.HasCommand || resp.Command == nil || resp.Command.ID != "fresh" {
		t.Fatalf("应下发仍有效的指令 fresh，实际 %+v", resp.Command)
	}
	result, acked := bus.acked["stale"]
	if !acked || result.Success {
		t.Fatalf("过期指令应被确认为失败，实际 %+v", result)
	}
	if repo.row.Status != command.StatusTimeout {
		t.Errorf("过期指令的历史状态 = %q, want %q", repo.row.Status, command.StatusTimeout)
	}
	if repo.row.ErrorMessage == "" {
		t.Error("过期指令的历史应写明原因")
	}
}

func TestHandleCommands_OnlyExpiredCommands(t *testing.T) {
	now := time.Now()
	bus := &fakeBus{queue: []*command.Command{
		{ID: "a", Action: command.ActionScale, CreatedAt: now.Add(-10 * time.Minute)},
		{ID: "b", Action: command.ActionScale, CreatedAt: now.Add(-9 * time.Minute)},
	}}
	s := &Server{bus: bus, timeout: time.Second}

	if resp := pollCommands(t, s); resp.HasCommand {
		t.Fatalf("全部过期时不应下发任何指令，实际 %+v", resp.Command)
	}
	if len(bus.acked) != 2 {
		t.Errorf("两条过期指令都应被确认，实际 %d 条", len(bus.acked))
	}
}

func TestHandleCommands_FreshCommandIsDelivered(t *testing.T) {
	bus := &fakeBus{queue: []*command.Command{{ID: "c", Action: command.ActionScale, CreatedAt: time.Now()}}}
	s := &Server{bus: bus, timeout: time.Second}

	resp := pollCommands(t, s)
	if !resp.HasCommand || resp.Command.ID != "c" {
		t.Fatalf("有效指令应正常下发，实际 %+v", resp.Command)
	}
	if len(bus.acked) != 0 {
		t.Errorf("有效指令不应被提前确认")
	}
}

// Agent 回报的失败类别要原样进队列（界面按它说原因）；不认识的类别按「其他失败」
func TestHandleResult_KeepsFailureCode(t *testing.T) {
	for _, c := range []struct{ sent, want string }{
		{command.CodeForbidden, command.CodeForbidden},
		{"brand_new", command.CodeFailed},
		{"", ""},
	} {
		bus := &fakeBus{}
		s := &Server{bus: bus, timeout: time.Second}
		body := `{"clusterId":"c1","commandId":"cmd-1","success":false,"error":"raw","code":"` + c.sent + `","execTime":5000000}`
		rec := httptest.NewRecorder()
		s.handleResult(rec, httptest.NewRequest(http.MethodPost, "/agent/result", strings.NewReader(body)))
		got := bus.acked["cmd-1"]
		if rec.Code != http.StatusOK || got == nil || got.Code != c.want || got.ExecTime != 5*time.Millisecond {
			t.Errorf("回报 %q：%d %+v", c.sent, rec.Code, got)
		}
	}
}

// 来取指令的连接已经断了：取出来的（含不留痕的查询）放回队列，不白白丢掉
func TestHandleCommands_DisconnectedPollReturnsCommand(t *testing.T) {
	bus := &fakeBus{queue: []*command.Command{{ID: "q", Action: command.ActionQueryLogs, Source: command.SourceWeb, CreatedAt: time.Now()}}}
	s := &Server{bus: bus, timeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	s.handleCommands(rec, httptest.NewRequest(http.MethodGet, "/agent/commands?cluster_id=c1&topic=ops", nil).WithContext(ctx))
	if len(bus.queue) != 1 || rec.Body.Len() != 0 {
		t.Errorf("应放回队列：队列 %d 条，响应 %q", len(bus.queue), rec.Body)
	}
}

type brokenGate struct{}

func (brokenGate) AllowDelivery(context.Context, string) (bool, error) {
	return false, errors.New("database is locked")
}

// 核对不了还该不该下发时：会改集群的不交、留在队列；只读的照常交
func TestHandleCommands_GateErrorHoldsOnlyWrites(t *testing.T) {
	for action, delivered := range map[string]bool{command.ActionRestart: false, command.ActionGetLogs: true} {
		bus := &fakeBus{queue: []*command.Command{{ID: "c", Action: action, Source: command.SourceWeb, CreatedAt: time.Now()}}}
		s := &Server{bus: bus, cmdRepo: &fakeCmdRepo{known: []string{"c"}}, gate: brokenGate{}, timeout: time.Second}
		rec := httptest.NewRecorder()
		s.handleCommands(rec, httptest.NewRequest(http.MethodGet, "/agent/commands?cluster_id=c1&topic=ops", nil))
		if (rec.Code == http.StatusOK) != delivered || (len(bus.queue) == 0) != delivered {
			t.Errorf("%s：%d，队列 %d 条", action, rec.Code, len(bus.queue))
		}
	}
}
