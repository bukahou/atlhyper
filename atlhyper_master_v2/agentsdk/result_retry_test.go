package agentsdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/mq/memory"
	"AtlHyper/model_v3/command"
)

// flakyCmdRepo UpdateFrom 前 failUpdates 次失败；只有成功的才写进 row
type flakyCmdRepo struct {
	database.CommandHistoryRepository
	mu          sync.Mutex
	row         *database.CommandHistory
	failUpdates int
	updates     int // 尝试 UpdateFrom 的次数（含失败）
}

func (f *flakyCmdRepo) GetByCommandID(_ context.Context, _ string) (*database.CommandHistory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.row == nil {
		return nil, nil
	}
	cp := *f.row
	return &cp, nil
}

func (f *flakyCmdRepo) UpdateFrom(_ context.Context, cmd *database.CommandHistory, from ...string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates++
	if f.updates <= f.failUpdates {
		return false, errors.New("database is locked")
	}
	if !slices.Contains(from, f.row.Status) {
		return false, nil
	}
	cp := *cmd
	f.row = &cp
	return true, nil
}

func (f *flakyCmdRepo) snapshot() (database.CommandHistory, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.row, f.updates
}

// newResultServer 一个带内存队列与指令历史的 Server；指令 cmd-1 已入队并被 Agent 取走
func newResultServer(t *testing.T, repo *flakyCmdRepo, delays []time.Duration) (*Server, *memory.MemoryBus) {
	t.Helper()
	bus := memory.NewMemoryBus()
	if err := bus.EnqueueCommand("c1", "ops", &command.Command{ID: "cmd-1", ClusterID: "c1", Action: command.ActionRestart, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	s := NewServer(Config{Bus: bus, CmdRepo: repo, AuthMode: AuthModeOff})
	s.persistRetryDelays = delays
	t.Cleanup(func() { _ = s.Stop() })
	return s, bus
}

func postResult(t *testing.T, s *Server, result command.Result) int {
	t.Helper()
	body, _ := json.Marshal(result)
	rec := httptest.NewRecorder()
	s.handleResult(rec, httptest.NewRequest(http.MethodPost, "/agent/result", bytes.NewReader(body)))
	return rec.Code
}

func pendingRow() *database.CommandHistory {
	return &database.CommandHistory{CommandID: "cmd-1", ClusterID: "c1", Action: command.ActionRestart, Status: command.StatusPending, CreatedAt: time.Now()}
}

// 结果写历史失败一次：主控按指令号重试，历史最终是执行结果
func TestHandleResult_RetriesPersistUntilStored(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 1}
	s, _ := newResultServer(t, repo, []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})

	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true, Output: "done"}); code != http.StatusOK {
		t.Fatalf("回报的状态码 = %d", code)
	}
	s.persistRetries.Wait()
	row, updates := repo.snapshot()
	if row.Status != command.StatusSuccess || row.FinishedAt == nil || updates != 2 {
		t.Errorf("重试后历史应为 success：status=%q finished=%v updates=%d", row.Status, row.FinishedAt, updates)
	}
}

// 一直写不进：重试到上限就停（1 次 + 每个间隔一次），历史留在等待中，之后由结果未知的规则接手
func TestHandleResult_PersistRetriesStopAtLimit(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 1 << 30}
	s, bus := newResultServer(t, repo, []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})

	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusOK {
		t.Fatalf("回报的状态码 = %d（Agent 不重发，照旧回 200）", code)
	}
	s.persistRetries.Wait()
	row, updates := repo.snapshot()
	if updates != 4 || row.Status != command.StatusPending {
		t.Errorf("应试 4 次后停：updates=%d status=%q", updates, row.Status)
	}
	if st, _ := bus.GetCommandStatus("cmd-1"); st == nil || st.Status != command.StatusSuccess {
		t.Errorf("重试期间与之后内存里的结论还在（到保留期才清）：%+v", st)
	}
}

// 停机打断重试：不再等下一次
func TestHandleResult_StopEndsPersistRetries(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 1 << 30}
	s, _ := newResultServer(t, repo, []time.Duration{time.Hour})
	postResult(t, s, command.Result{CommandID: "cmd-1", Success: true})

	done := make(chan struct{})
	go func() { _ = s.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("停机没打断重试")
	}
	if _, updates := repo.snapshot(); updates != 1 {
		t.Errorf("停机后不应再试：updates=%d", updates)
	}
}

// 重试总时长远短于内存里保留已完成状态的时长：重试期间结论不会被清掉
func TestPersistRetryBudgetWithinRetention(t *testing.T) {
	var total time.Duration
	for _, d := range defaultPersistRetryDelays {
		total += d
	}
	if total <= 0 || total > memory.FinishedRetention/2 {
		t.Errorf("重试合计 %s，应远短于保留期 %s", total, memory.FinishedRetention)
	}
}

// 同一条结果回报两次：已存成功的不被第二次回报改坏
func TestPersistResult_DuplicateReportKeepsStored(t *testing.T) {
	finished := time.Now().Add(-time.Minute)
	repo := &flakyCmdRepo{row: &database.CommandHistory{CommandID: "cmd-1", Status: command.StatusSuccess, FinishedAt: &finished, CreatedAt: finished.Add(-time.Second)}}
	s := &Server{cmdRepo: repo}
	if err := s.persistResult(context.Background(), "", "cmd-1", &command.Result{CommandID: "cmd-1", Success: false, Error: "again"}); err != nil {
		t.Fatal(err)
	}
	row, updates := repo.snapshot()
	if row.Status != command.StatusSuccess || updates != 0 || !row.FinishedAt.Equal(finished) {
		t.Errorf("已存的结果被改了：status=%q updates=%d", row.Status, updates)
	}
}

// 已记为结果未知的指令，迟到的结果照常补上
func TestPersistResult_LateResultReplacesUnknown(t *testing.T) {
	repo := &flakyCmdRepo{row: &database.CommandHistory{CommandID: "cmd-1", Status: command.StatusUnknown, ErrorMessage: "x", CreatedAt: time.Now().Add(-time.Hour)}}
	s := &Server{cmdRepo: repo}
	if err := s.persistResult(context.Background(), "", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true}); err != nil {
		t.Fatal(err)
	}
	if row, _ := repo.snapshot(); row.Status != command.StatusSuccess || row.ErrorMessage != "" {
		t.Errorf("结果未知之后到的结果应补上：status=%q err=%q", row.Status, row.ErrorMessage)
	}
}

// 第一次回报的结论写历史失败、之后又来一条相反的回报：历史与内存里的结论以同一条（第一次的）为准，不一个成功一个失败
func TestHandleResult_ContraryReportAfterPersistFailureKeepsFirst(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 1}
	s, bus := newResultServer(t, repo, []time.Duration{time.Hour}) // 第一次的重试排在后面，先到的是相反的回报
	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusOK {
		t.Fatalf("第一次回报：%d", code)
	}
	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: false, Error: "boom"}); code != http.StatusOK {
		t.Fatalf("相反的回报：%d", code)
	}
	row, _ := repo.snapshot()
	st, _ := bus.GetCommandStatus("cmd-1")
	if st == nil || st.Status != command.StatusSuccess {
		t.Fatalf("内存里以第一次为准：%+v", st)
	}
	if row.Status != command.StatusSuccess || row.ErrorMessage != "" {
		t.Errorf("历史也以第一次（成功）为准：status=%q err=%q", row.Status, row.ErrorMessage)
	}
}

// 对照：内存里已没有这条指令（过了保留期、或主控重启）时，回报照常写进还没有结论的历史
func TestHandleResult_UnknownToQueueStillPersisted(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow()}
	s := NewServer(Config{Bus: memory.NewMemoryBus(), CmdRepo: repo, AuthMode: AuthModeOff})
	t.Cleanup(func() { _ = s.Stop() })
	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: false, Error: "boom"}); code != http.StatusOK {
		t.Fatalf("回报：%d", code)
	}
	if row, _ := repo.snapshot(); row.Status != command.StatusFailed {
		t.Errorf("历史写这一次的结论：%q", row.Status)
	}
}
