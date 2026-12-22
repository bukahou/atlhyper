package scheduler

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/command"
)

// laneMaster 假的 Master：只读与会改集群的各一条队列，limit 是给的上限；old 时像旧版那样不认识分开取
type laneMaster struct {
	mu            sync.Mutex
	reads, writes []command.Command
	limit         int
	old           atomic.Bool
	reported      []command.Result
}

func (m *laneMaster) pop(queues ...*[]command.Command) *command.Command {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, q := range queues {
		if len(*q) > 0 {
			cmd := (*q)[0]
			*q = (*q)[1:]
			return &cmd
		}
	}
	return nil
}

func (m *laneMaster) add(q *[]command.Command, cmds ...command.Command) {
	m.mu.Lock()
	defer m.mu.Unlock()
	*q = append(*q, cmds...)
}

func (m *laneMaster) gateway() *mock.MasterGateway {
	list := func(c *command.Command) []command.Command {
		if c == nil {
			return nil
		}
		return []command.Command{*c}
	}
	return &mock.MasterGateway{
		PollCommandsFn: func(_ context.Context, topic string) ([]command.Command, error) {
			if topic != agentproto.TopicOps {
				return nil, nil
			}
			return list(m.pop(&m.writes, &m.reads)), nil
		},
		PollWritesFn: func(_ context.Context, topic string) ([]command.Command, error) {
			if topic != agentproto.TopicOps {
				return nil, nil
			}
			if m.old.Load() { // 旧版不认识 reads=separate，照旧都给
				return list(m.pop(&m.writes, &m.reads)), nil
			}
			return list(m.pop(&m.writes)), nil
		},
		CheckReadsFn: func(context.Context, string) (int, error) {
			if m.old.Load() {
				return 0, gateway.ErrReadsUnsupported
			}
			return 1, nil
		},
		PollReadsFn: func(_ context.Context, topic string) (*agentproto.CommandResponse, error) {
			if m.old.Load() {
				return nil, gateway.ErrReadsUnsupported
			}
			if topic != agentproto.TopicOps {
				return &agentproto.CommandResponse{MaxParallel: 1}, nil
			}
			m.mu.Lock()
			limit := m.limit
			m.mu.Unlock()
			cmd := m.pop(&m.reads)
			return &agentproto.CommandResponse{HasCommand: cmd != nil, Command: cmd, MaxParallel: limit}, nil
		},
		ReportResultFn: func(_ context.Context, r *command.Result) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.reported = append(m.reported, *r)
			return nil
		},
	}
}

func (m *laneMaster) results() []command.Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]command.Result(nil), m.reported...)
}

// countingWork 执行一条要 cost 这么久，记下同时几条
type countingWork struct {
	cost               time.Duration
	reads, writes      atomic.Int32
	maxReads, maxTotal atomic.Int32
	maxWrites          atomic.Int32
	ran                sync.Map
}

func peak(max *atomic.Int32, n int32) {
	for m := max.Load(); n > m && !max.CompareAndSwap(m, n); m = max.Load() {
	}
}

func (w *countingWork) Execute(ctx context.Context, cmd *command.Command) *command.Result {
	running, top := &w.reads, &w.maxReads
	if command.IsWriteAction(cmd.Action) {
		running, top = &w.writes, &w.maxWrites
	}
	peak(top, running.Add(1))
	peak(&w.maxTotal, w.reads.Load()+w.writes.Load())
	defer running.Add(-1)
	w.ran.Store(cmd.ID, true)
	select {
	case <-time.After(w.cost):
	case <-ctx.Done():
	}
	return &command.Result{CommandID: cmd.ID, Success: true}
}

func startLane(t *testing.T, m *laneMaster, work *countingWork) *Scheduler {
	t.Helper()
	s := New(Config{SnapshotInterval: time.Hour, CommandPollInterval: time.Millisecond, HeartbeatInterval: time.Hour, SnapshotTimeout: time.Second,
		SnapshotPushTimeout: time.Second, CommandPollTimeout: time.Second, HeartbeatTimeout: time.Second},
		&mock.SnapshotService{}, work, m.gateway())
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop() })
	return s
}

func waitResults(t *testing.T, m *laneMaster, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); len(m.results()) < n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("只回报了 %d 条，应有 %d 条", len(m.results()), n)
		}
	}
}

func commandsOf(action string, ids ...string) (out []command.Command) {
	for _, id := range ids {
		out = append(out, command.Command{ID: id, Action: action, Source: command.SourceWeb})
	}
	return out
}

// 只读指令同时跑几条由 Master 给；给得再大也不超过 Agent 自己的上限
func TestReadLane_ParallelCapFromMaster(t *testing.T) {
	ids := make([]string, 40)
	for i := range ids {
		ids[i] = "q" + string(rune('A'+i))
	}
	for _, c := range []struct {
		name        string
		limit, want int32
	}{{"3 条", 3, 3}, {"1 条就是一条一条", 1, 1}, {"过大的按 Agent 的上限", 50, maxReadParallel}} {
		t.Run(c.name, func(t *testing.T) {
			m := &laneMaster{limit: int(c.limit), reads: commandsOf(command.ActionQueryTraces, ids...)}
			work := &countingWork{cost: 5 * time.Millisecond}
			startLane(t, m, work)
			waitResults(t, m, len(ids))
			if got := work.maxReads.Load(); got > c.want || (c.want > 1 && got < 2) {
				t.Errorf("最多同时 %d 条，应不超过 %d", got, c.want)
			}
		})
	}
}

// 从只读通道来的会改集群的指令不执行（那里几条同时跑），回报明说没执行
func TestReadLane_RefusesWrites(t *testing.T) {
	m := &laneMaster{limit: 4, reads: append(commandsOf(command.ActionRestart, "w1"), commandsOf("something_new", "u1")...)}
	work := &countingWork{}
	startLane(t, m, work)
	waitResults(t, m, 2)
	for _, r := range m.results() {
		if r.Success || r.Code != command.CodeRejected {
			t.Errorf("%+v", r)
		}
		if _, ran := work.ran.Load(r.CommandID); ran {
			t.Errorf("%s 执行了", r.CommandID)
		}
	}
}

// 新版 Agent 对旧版 Master：都从原来那条取，一条一条做
func TestReadLane_OldMasterStaysSerial(t *testing.T) {
	m := &laneMaster{limit: 4, reads: commandsOf(command.ActionQueryTraces, "q1", "q2", "q3", "q4"), writes: commandsOf(command.ActionRestart, "w1", "w2")}
	m.old.Store(true)
	work := &countingWork{cost: 5 * time.Millisecond}
	startLane(t, m, work)
	waitResults(t, m, 6)
	if got := work.maxTotal.Load(); got != 1 {
		t.Errorf("同时跑了 %d 条", got)
	}
}

// 用着用着 Master 换回旧版：通道关掉，之后的都从原来那条取，会改集群的始终一条一条
func TestReadLane_MasterRolledBack(t *testing.T) {
	m := &laneMaster{limit: 4, reads: commandsOf(command.ActionQueryTraces, "q1", "q2", "q3", "q4")}
	work := &countingWork{cost: 5 * time.Millisecond}
	startLane(t, m, work)
	waitResults(t, m, 4)
	if work.maxReads.Load() < 2 {
		t.Fatalf("新版时应同时跑几条：%d", work.maxReads.Load())
	}
	m.old.Store(true)
	time.Sleep(20 * time.Millisecond)
	work.maxTotal.Store(0)
	m.add(&m.reads, commandsOf(command.ActionQueryTraces, "q5", "q6", "q7")...)
	m.add(&m.writes, commandsOf(command.ActionRestart, "w1", "w2", "w3")...)
	waitResults(t, m, 10)
	if work.maxTotal.Load() != 1 || work.maxWrites.Load() != 1 {
		t.Errorf("换回旧版之后同时 %d 条、写最多同时 %d 条", work.maxTotal.Load(), work.maxWrites.Load())
	}
}

// Master 从旧版换成新版：到点再问，之后分开取
func TestReadLane_MasterUpgradedLater(t *testing.T) {
	s := &Scheduler{config: Config{CommandPollInterval: time.Millisecond, CommandPollTimeout: time.Second}, commandSvc: &countingWork{}}
	m := &laneMaster{limit: 2}
	m.old.Store(true)
	s.masterGw = m.gateway()
	var cancel context.CancelFunc
	s.ctx, cancel = context.WithCancel(context.Background())
	defer func() { cancel(); s.wg.Wait() }()
	lane := newReadLane(agentproto.TopicOps)
	s.keepReadLane(lane)
	if lane.open.Load() || lane.nextCheck.IsZero() {
		t.Fatalf("旧版：不开，隔一会儿再问（%v）", lane.nextCheck)
	}
	m.old.Store(false)
	s.keepReadLane(lane)
	if lane.open.Load() {
		t.Fatal("还没到再问的时候")
	}
	lane.nextCheck = time.Now().Add(-time.Second)
	s.keepReadLane(lane)
	if !lane.open.Load() {
		t.Fatal("换成新版后到点应开")
	}
	m.old.Store(true) // 又换回旧版：通道关掉，之后到点会再问
	for deadline := time.Now().Add(2 * time.Second); lane.open.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("换回旧版后通道应关掉")
		}
	}
}

// 停机：正在跑的只读指令被取消，Stop 等它们收尾
func TestReadLane_StopWaitsForRunning(t *testing.T) {
	m := &laneMaster{limit: 4, reads: commandsOf(command.ActionQueryTraces, "q1", "q2")}
	work := &countingWork{cost: time.Minute}
	s := startLane(t, m, work)
	for deadline := time.Now().Add(2 * time.Second); work.reads.Load() < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("没跑起来")
		}
	}
	start := time.Now()
	_ = s.Stop()
	if work.reads.Load() != 0 || time.Since(start) > 2*time.Second {
		t.Errorf("停机后还有 %d 条在跑，用了 %v", work.reads.Load(), time.Since(start))
	}
}
