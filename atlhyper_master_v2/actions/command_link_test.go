package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/mq/memory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 方案的指令走完整的一条链：方案服务 → 指令服务 → 内存队列 → Agent 入口 → 指令历史（同一个库）。Agent 由测试扮：按线上的请求取指令、回报结果

type alwaysOnline struct{}

func (alwaysOnline) IsClusterOnline(string) bool { return true }

func (alwaysOnline) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{}, nil
}

type linkHarness struct {
	*harness
	bus    *memory.MemoryBus
	ops    *operations.CommandService
	server *agentsdk.Server
}

// newLinkHarness 事件 inc-1 真在库里（异常中），方案服务读它
func newLinkHarness(t *testing.T) *linkHarness {
	t.Helper()
	h := newHarness(t)
	h.realIncident(t, "inc-1", string(aiops.StateIncident))
	h.svc.SetIncidentTimeline(h.db.AIOpsIncident)
	h.svc.SetCommandRecords(h.db.Command)
	l := &linkHarness{harness: h}
	l.connect(t)
	return l
}

// connect 接上一套新的队列、指令服务与 Agent 入口（主控重启后就是这样：库还在，内存里的都没了）
func (l *linkHarness) connect(t *testing.T) {
	t.Helper()
	l.bus = memory.NewMemoryBus()
	l.ops = operations.NewCommandService(l.bus, l.db.Command, alwaysOnline{})
	l.svc.cmds = l.ops
	l.server = agentsdk.NewServer(agentsdk.Config{Bus: l.bus, CmdRepo: l.db.Command, Gate: l.svc, NoteReceipt: NoteLateReceipt, AuthMode: agentsdk.AuthModeOff, CommandTimeout: 20 * time.Millisecond})
	server := l.server
	t.Cleanup(func() { _ = server.Stop() })
}

func (l *linkHarness) serve(method, path string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("X-Cluster-ID", "c1")
	req.Header.Set(agentproto.Header, agentproto.HeaderValue())
	rec := httptest.NewRecorder()
	l.server.Handler().ServeHTTP(rec, req)
	return rec
}

// poll Agent 取一次指令；没有时为 nil
func (l *linkHarness) poll(t *testing.T) *command.Command {
	t.Helper()
	rec := l.serve(http.MethodGet, "/agent/commands?cluster_id=c1&topic=ops", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("取指令：%d %s", rec.Code, rec.Body)
	}
	var resp struct {
		Command *command.Command `json:"command"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Command
}

// pollCtx 用给定的 ctx 取一次（模拟来取的连接断了）：没拿到响应体时返回错误
func (l *linkHarness) pollCtx(ctx context.Context) (*command.Command, error) {
	req := httptest.NewRequest(http.MethodGet, "/agent/commands?cluster_id=c1&topic=ops", nil).WithContext(ctx)
	req.Header.Set("X-Cluster-ID", "c1")
	req.Header.Set(agentproto.Header, agentproto.HeaderValue())
	rec := httptest.NewRecorder()
	l.server.Handler().ServeHTTP(rec, req)
	var resp struct {
		Command *command.Command `json:"command"`
	}
	err := json.Unmarshal(rec.Body.Bytes(), &resp)
	return resp.Command, err
}

// report Agent 回报一次结果，返回状态码
func (l *linkHarness) report(t *testing.T, res command.Result) int {
	t.Helper()
	body, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	return l.serve(http.MethodPost, "/agent/result", body).Code
}

// approve 批准（指令已入队，Agent 还没来取）
func (l *linkHarness) approve(t *testing.T, id string) *model.ActionPlan {
	t.Helper()
	p, err := l.svc.Approve(context.Background(), id, model.PlanActor{Name: "alice", UserID: 7})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (l *linkHarness) moveIncident(t *testing.T, state string) {
	t.Helper()
	if err := l.db.AIOpsIncident.UpdateState(context.Background(), "inc-1", state); err != nil {
		t.Fatal(err)
	}
}

func (l *linkHarness) history(t *testing.T, cmdID string) *database.CommandHistory {
	t.Helper()
	row, err := l.db.Command.GetByCommandID(context.Background(), cmdID)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// timelineKinds 事件时间线里方案的几条：「类型/批准人或撤回的人/说明代码」
func (l *linkHarness) timelineKinds(t *testing.T) []string {
	t.Helper()
	rows, err := l.db.AIOpsIncident.GetTimeline(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range rows {
		var d aiops.PlanStepDetail
		if json.Unmarshal([]byte(r.Detail), &d) == nil && d.PlanID != "" {
			out = append(out, r.EventType+"/"+d.Actor+"/"+d.Code)
		}
	}
	return out
}
