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

func (f *flakyCmdRepo) GetByCommandID(_ context.Context, cmdID string) (*database.CommandHistory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.row == nil || f.row.CommandID != cmdID {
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

// 结果写历史失败一次：回 503（⛔ 没存下不说收到了），主控按指令号重试，历史最终是执行结果，存下之后才唤醒等结果的一方
func TestHandleResult_RetriesPersistUntilStored(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 1}
	s, bus := newResultServer(t, repo, []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})

	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusServiceUnavailable {
		t.Fatalf("没存下的回报：%d", code)
	}
	s.persistRetries.Wait()
	row, updates := repo.snapshot()
	if row.Status != command.StatusSuccess || row.FinishedAt == nil || updates != 2 {
		t.Errorf("重试后历史应为 success：status=%q finished=%v updates=%d", row.Status, row.FinishedAt, updates)
	}
	if st, _ := bus.GetCommandStatus("cmd-1"); st == nil || st.Status != command.StatusSuccess {
		t.Errorf("存下之后等结果的一方也拿到：%+v", st)
	}
	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusOK {
		t.Errorf("已存下的再报一次：%d，应说收到了", code)
	}
}

// 一直写不进：重试到上限就停（1 次 + 每个间隔一次），历史留在等待中，之后由结果未知的规则接手
func TestHandleResult_PersistRetriesStopAtLimit(t *testing.T) {
	repo := &flakyCmdRepo{row: pendingRow(), failUpdates: 1 << 30}
	s, bus := newResultServer(t, repo, []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})

	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusServiceUnavailable {
		t.Fatalf("没存下的回报：%d", code)
	}
	// Agent 又来报一次：还是没存下，不另起一轮重试
	postResult(t, s, command.Result{CommandID: "cmd-1", Success: true})
	s.persistRetries.Wait()
	row, updates := repo.snapshot()
	if updates != 5 || row.Status != command.StatusPending {
		t.Errorf("两次回报各试 1 次、后台只有一轮 3 次：updates=%d status=%q", updates, row.Status)
	}
	if st, _ := bus.GetCommandStatus("cmd-1"); st == nil || st.Result != nil {
		t.Errorf("没存下的结论不交给等结果的一方：%+v", st)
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
	if _, err := s.persistResult(context.Background(), "", "cmd-1", &command.Result{CommandID: "cmd-1", Success: false, Error: "again"}); err != nil {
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
	if _, err := s.persistResult(context.Background(), "", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true}); err != nil {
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
	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true}); code != http.StatusServiceUnavailable {
		t.Fatalf("第一次回报没存下：%d", code)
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

// 读类指令写不进历史时，等着看的人照样拿到内容；回报仍回 503，不说存下了
func TestHandleResult_ReadOutputReachesWaiterEvenIfHistoryFails(t *testing.T) {
	repo := &flakyCmdRepo{row: &database.CommandHistory{CommandID: "cmd-1", ClusterID: "c1", Action: command.ActionGetLogs, Status: command.StatusRunning, CreatedAt: time.Now()}, failUpdates: 1 << 30}
	bus := memory.NewMemoryBus()
	if err := bus.EnqueueCommand("c1", "ops", &command.Command{ID: "cmd-1", ClusterID: "c1", Action: command.ActionGetLogs, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	s := NewServer(Config{Bus: bus, CmdRepo: repo, AuthMode: AuthModeOff})
	s.persistRetryDelays = []time.Duration{time.Millisecond}
	t.Cleanup(func() { _ = s.Stop() })
	if code := postResult(t, s, command.Result{CommandID: "cmd-1", Success: true, Output: "log line"}); code != http.StatusServiceUnavailable {
		t.Errorf("没存下：%d", code)
	}
	if res, err := bus.WaitCommandResult(context.Background(), "cmd-1", time.Second); err != nil || res.Output != "log line" {
		t.Errorf("等着看的人应拿到内容：%+v %v", res, err)
	}
}

// 队列与历史里都没有这条指令（历史过了保留期已清、主控重启过）：明确拒绝，Agent 不用再报。对照：队列里有而不留痕的查询照常收下
func TestHandleResult_GoneCommandIsRefusedForGood(t *testing.T) {
	repo := &flakyCmdRepo{}
	s, bus := newResultServer(t, repo, nil)
	if code := postResult(t, s, command.Result{CommandID: "cmd-gone", Success: true}); code != http.StatusGone {
		t.Errorf("已清掉的指令：%d", code)
	}
	if err := bus.EnqueueCommand("c1", "ops", &command.Command{ID: "q-1", ClusterID: "c1", Action: command.ActionQueryLogs, Source: command.SourceWeb, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if code := postResult(t, s, command.Result{CommandID: "q-1", Success: true, Output: "[]"}); code != http.StatusOK {
		t.Errorf("不留痕的查询：%d", code)
	}
}
