package operations

import (
	"context"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq/memory"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/command"
)

// historyTable 按 List 的筛选（状态、创建时间早于、分页，新的在前）与 UpdateFrom 工作的指令历史
type historyTable struct {
	mockCommandRepo
	mu   sync.Mutex
	rows map[string]*database.CommandHistory
}

func newHistoryTable(rows ...*database.CommandHistory) *historyTable {
	t := &historyTable{rows: map[string]*database.CommandHistory{}}
	for _, r := range rows {
		t.rows[r.CommandID] = r
	}
	return t
}

func (h *historyTable) List(_ context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []*database.CommandHistory
	for _, r := range h.rows {
		if (opts.Status == "" || r.Status == opts.Status) && (opts.Until.IsZero() || r.CreatedAt.Before(opts.Until)) {
			cp := *r
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if opts.Offset >= len(out) {
		return nil, nil
	}
	out = out[opts.Offset:]
	if opts.Limit > 0 && len(out) > opts.Limit {
		out = out[:opts.Limit]
	}
	return out, nil
}

func (h *historyTable) Create(_ context.Context, cmd *database.CommandHistory) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	cp := *cmd
	h.rows[cmd.CommandID] = &cp
	return nil
}

func (h *historyTable) UpdateFrom(_ context.Context, cmd *database.CommandHistory, from ...string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r, ok := h.rows[cmd.CommandID]; !ok || !slices.Contains(from, r.Status) {
		return false, nil
	}
	cp := *cmd
	h.rows[cmd.CommandID] = &cp
	return true, nil
}

func (h *historyTable) GetByCommandID(_ context.Context, id string) (*database.CommandHistory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r, ok := h.rows[id]; ok {
		cp := *r
		return &cp, nil
	}
	return nil, nil
}

func (h *historyTable) status(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rows[id].Status
}

func row(id, status string, created time.Time) *database.CommandHistory {
	return &database.CommandHistory{CommandID: id, ClusterID: "c1", Action: command.ActionRestart, Status: status, CreatedAt: created}
}

// 主控重启：新建的服务、历史里留着没结束的指令、内存队列是空的 → 已被取走的记结果未知；
// 还停在等待中的写指令没被取走过（取走必先记执行中）→ 记超时、确定没执行；等待中的只读指令分不清，记结果未知
func TestMarkLostResults_AfterRestart(t *testing.T) {
	now := time.Now()
	table := newHistoryTable(row("old", command.StatusPending, now.Add(-10*time.Minute)),
		row("just-before-restart", command.StatusPending, now.Add(-5*time.Second)),
		row("running", command.StatusRunning, now.Add(-time.Hour)))
	read := row("read", command.StatusPending, now.Add(-time.Hour))
	read.Action = command.ActionGetLogs
	table.rows["read"] = read
	svc := NewCommandService(memory.NewMemoryBus(), table, presenceStub{})

	n, err := svc.MarkLostResults(context.Background(), now)
	if err != nil || n != 4 {
		t.Fatalf("应记 4 条：n=%d err=%v", n, err)
	}
	for id, want := range map[string]string{"old": command.StatusTimeout, "just-before-restart": command.StatusTimeout,
		"running": command.StatusUnknown, "read": command.StatusUnknown} {
		got, _ := table.GetByCommandID(context.Background(), id)
		if got.Status != want || got.ErrorMessage == "" {
			t.Errorf("%s：status=%q msg=%q，期望 %s 并写明原因", id, got.Status, got.ErrorMessage, want)
		}
	}
}

// 本进程里：内存队列还在跟踪的（排队中、执行中、结果还在重试写入）不动；刚建的（写历史到入队之间）不动；
// 没在跟踪、建了超过 ResultUnknownAfter 的才记结论
func TestMarkLostResults_SkipsTrackedAndFresh(t *testing.T) {
	boot := time.Now().Add(-time.Hour)
	now := time.Now()
	bus := memory.NewMemoryBus()
	if err := bus.EnqueueCommand("c1", "ops", &command.Command{ID: "tracked", ClusterID: "c1", CreatedAt: now.Add(-10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	table := newHistoryTable(row("tracked", command.StatusPending, now.Add(-10*time.Minute)),
		row("fresh", command.StatusPending, now.Add(-10*time.Second)),
		row("lost", command.StatusPending, now.Add(-2*ResultUnknownAfter)))
	svc := NewCommandService(bus, table, presenceStub{})
	svc.bootAt = boot

	if n, err := svc.MarkLostResults(context.Background(), now); err != nil || n != 1 {
		t.Fatalf("只应记 lost 一条：n=%d err=%v", n, err)
	}
	if table.status("tracked") != command.StatusPending || table.status("fresh") != command.StatusPending || table.status("lost") != command.StatusTimeout {
		t.Errorf("tracked=%s fresh=%s lost=%s", table.status("tracked"), table.status("fresh"), table.status("lost"))
	}
}

// 已有最终结果的不动：没被 Agent 取走而撤回 / 过期的仍是超时（没执行），不改成结果未知
func TestMarkLostResults_LeavesFinalRows(t *testing.T) {
	now := time.Now()
	table := newHistoryTable(row("withdrawn", command.StatusTimeout, now.Add(-time.Hour)),
		row("ok", command.StatusSuccess, now.Add(-time.Hour)), row("bad", command.StatusFailed, now.Add(-time.Hour)),
		row("unknown", command.StatusUnknown, now.Add(-time.Hour)))
	svc := NewCommandService(memory.NewMemoryBus(), table, presenceStub{})

	if n, err := svc.MarkLostResults(context.Background(), now); err != nil || n != 0 {
		t.Fatalf("不应改任何一条：n=%d err=%v", n, err)
	}
	for id, want := range map[string]string{"withdrawn": command.StatusTimeout, "ok": command.StatusSuccess, "bad": command.StatusFailed, "unknown": command.StatusUnknown} {
		if got := table.status(id); got != want {
			t.Errorf("%s：%s，期望 %s", id, got, want)
		}
	}
}

// 撤回（到时限没被取走）仍记超时：与结果未知的边界（阳性对照）
func TestWaitCommandResult_WithdrawnStaysTimeoutNotUnknown(t *testing.T) {
	now := time.Now()
	bus := memory.NewMemoryBus()
	table := newHistoryTable()
	svc := NewCommandService(bus, table, presenceStub{"test-cluster": true})
	resp, err := svc.CreateCommand(context.Background(), writeRequest(command.ActionRestart))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WaitCommandResult(context.Background(), resp.CommandID, 10*time.Millisecond); err == nil {
		t.Fatal("没人取走应超时")
	}
	if got := table.status(resp.CommandID); got != command.StatusTimeout {
		t.Fatalf("撤回的指令：%s，期望 timeout", got)
	}
	if n, _ := svc.MarkLostResults(context.Background(), now.Add(time.Hour)); n != 0 || table.status(resp.CommandID) != command.StatusTimeout {
		t.Errorf("撤回的指令不应改成结果未知：%s", table.status(resp.CommandID))
	}
}

// 很多条要记时分页处理，不漏
func TestMarkLostResults_Pages(t *testing.T) {
	now := time.Now()
	var rows []*database.CommandHistory
	for i := 0; i < 3*lostResultPage+7; i++ {
		rows = append(rows, row(time.Duration(i).String(), command.StatusPending, now.Add(-time.Hour-time.Duration(i)*time.Second)))
	}
	table := newHistoryTable(rows...)
	svc := NewCommandService(memory.NewMemoryBus(), table, presenceStub{})
	if n, err := svc.MarkLostResults(context.Background(), now); err != nil || n != len(rows) {
		t.Fatalf("n=%d err=%v，期望 %d", n, err, len(rows))
	}
}

// 用 SQLite 的指令历史跑一遍：重启前已被取走的记为结果未知，已有结论的不动
func TestMarkLostResults_SQLite(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	ctx := context.Background()
	now := time.Now()
	for _, r := range []*database.CommandHistory{row("before-restart", command.StatusRunning, now.Add(-3*time.Minute)), row("done", command.StatusSuccess, now.Add(-3*time.Minute))} {
		if err := db.Command.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewCommandService(memory.NewMemoryBus(), db.Command, presenceStub{})
	if n, err := svc.MarkLostResults(ctx, now); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if got, _ := db.Command.GetByCommandID(ctx, "before-restart"); got.Status != command.StatusUnknown || got.ErrorMessage == "" || got.FinishedAt != nil {
		t.Errorf("before-restart：%+v", got)
	}
	if got, _ := db.Command.GetByCommandID(ctx, "done"); got.Status != command.StatusSuccess {
		t.Errorf("done 不应改：%s", got.Status)
	}
}
