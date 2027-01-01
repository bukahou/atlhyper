package agentsdk

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq/memory"
	"AtlHyper/model_v3/command"
)

func postResultAs(t *testing.T, s *Server, reporter string, result command.Result) int {
	t.Helper()
	body, _ := json.Marshal(result)
	req := httptest.NewRequest(http.MethodPost, "/agent/result", bytes.NewReader(body))
	req.Header.Set("X-Cluster-ID", reporter)
	rec := httptest.NewRecorder()
	s.handleResult(rec, req)
	return rec.Code
}

// 内存队列里已经没有这条指令（主控重启过、或过了保留期）时，别的集群回报它的结果：不写进指令历史、回 403；
// 阳性对照：所属集群的回报照常写入
func TestHandleResult_OtherClusterCannotWriteHistoryAfterRestart(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow()} // 历史里这条指令属于 c1
	s := NewServer(Config{Bus: memory.NewMemoryBus(), CmdRepo: repo, AuthMode: AuthModeOff})
	s.persistRetryDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { _ = s.Stop() })

	if code := postResultAs(t, s, "c2", command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusForbidden {
		t.Fatalf("别的集群回报：%d，want 403", code)
	}
	row, updates := repo.snapshot()
	if row.Status != command.StatusPending || updates != 0 {
		t.Fatalf("别的集群的回报不写历史：%s，写了 %d 次", row.Status, updates)
	}
	if code := postResultAs(t, s, "c1", command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusOK {
		t.Fatalf("所属集群回报：%d", code)
	}
	if row, _ = repo.snapshot(); row.Status != command.StatusSuccess {
		t.Fatalf("所属集群的回报照常写入：%s", row.Status)
	}
}
