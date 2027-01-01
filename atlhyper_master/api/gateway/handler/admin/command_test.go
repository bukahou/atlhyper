package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// stubCommandSvc 只实现指令查询用到的三个方法。
type stubCommandSvc struct {
	service.Service
	status  *command.Status
	history []*database.CommandHistory
}

func (s *stubCommandSvc) GetCommandStatus(_ context.Context, _ string) (*command.Status, error) {
	return s.status, nil
}

func (s *stubCommandSvc) ListCommandHistory(_ context.Context, _ database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	return s.history, nil
}

func (s *stubCommandSvc) CountCommandHistory(_ context.Context, _ database.CommandQueryOpts) (int64, error) {
	return int64(len(s.history)), nil
}

const secretOutput = `{"password":"hunter2"}`

// bus 内存里的结果仍带 Output（同步等待方要用），状态接口返回前必须剥掉，且不得改动 bus 里的原值。
func TestGetStatus_StripsOutput(t *testing.T) {
	inBus := &command.Result{CommandID: "c1", Success: true, Output: secretOutput}
	h := NewCommandHandler(&stubCommandSvc{status: &command.Status{CommandID: "c1", Status: "success", Result: inBus}})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v2/commands/c1", nil)
	req.SetPathValue("id", "c1")
	h.GetStatus(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("响应不得含 output，得到 %s", rec.Body.String())
	}
	if inBus.Output != secretOutput {
		t.Error("不得修改 bus 内存里的原始结果")
	}
}
