package agentsdk_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/scheduler"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/intake/mq/memory"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 主控的指令通道与真的 Agent 调度器接在一起（中间是真的 HTTP），只有 Agent 执行指令那一步是可控的假查询：
// 量页面从发出到拿到要多久、同时跑了几条、写集群的指令是不是仍然一条一条

// online 集群一直在线
type online struct{}

func (online) IsClusterOnline(string) bool { return true }

func (online) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{}, nil
}

// noSnapshots 不采快照（只测指令通道）
type noSnapshots struct{}

func (noSnapshots) Collect(context.Context) (*cluster.ClusterSnapshot, error) {
	return nil, errors.New("测试里不采快照")
}
func (noSnapshots) RefreshOTel(context.Context) {}

// ran 执行过的一条指令
type ran struct {
	action, sub, name string
	from, to          time.Time
}

// fakeAgentWork Agent 执行指令：按子动作给耗时，记下同时几条
type fakeAgentWork struct {
	cost func(*command.Command) time.Duration

	mu                    sync.Mutex
	done                  []ran
	reads, writes         int // 正在跑的
	maxReads, maxWrites   int
	writesDuringOtherRead int // 写的时候有读在跑（允许，只记数）
}

func (f *fakeAgentWork) Execute(ctx context.Context, cmd *command.Command) *command.Result {
	write := command.IsWriteAction(cmd.Action)
	f.mu.Lock()
	if write {
		f.writes++
		f.maxWrites = max(f.maxWrites, f.writes)
	} else {
		f.reads++
		f.maxReads = max(f.maxReads, f.reads)
	}
	f.mu.Unlock()
	from := time.Now()
	select {
	case <-time.After(f.cost(cmd)):
	case <-ctx.Done():
	}
	sub, _ := cmd.Params["sub_action"].(string)
	f.mu.Lock()
	if write {
		f.writes--
	} else {
		f.reads--
	}
	f.done = append(f.done, ran{action: cmd.Action, sub: sub, name: cmd.Name, from: from, to: time.Now()})
	f.mu.Unlock()
	out := "[]"
	if sub == command.TraceTopology {
		out = `{"nodes":[],"edges":[]}`
	}
	return &command.Result{CommandID: cmd.ID, Success: true, Output: out, ExecutedAt: from, ExecTime: time.Since(from)}
}

func (f *fakeAgentWork) snapshot() (done []ran, maxReads, maxWrites int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ran(nil), f.done...), f.maxReads, f.maxWrites
}

// channelRig 主控 + 一个真的 Agent 调度器
type channelRig struct {
	cmds *operations.CommandService
	work *fakeAgentWork
	hist database.CommandHistoryRepository
}

func newChannelRig(t *testing.T, cost func(*command.Command) time.Duration) *channelRig {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	bus := memory.NewMemoryBus()
	srv := agentsdk.NewServer(agentsdk.Config{CommandTimeout: 2 * time.Second, Bus: bus, CmdRepo: db.Command, AuthMode: agentsdk.AuthModeOff,
		Parallel: agentsdk.ParallelReads{Ops: 4, AI: 2}})
	web := httptest.NewServer(srv.Handler())
	work := &fakeAgentWork{cost: cost}
	agent := scheduler.New(scheduler.Config{SnapshotInterval: time.Hour, CommandPollInterval: 5 * time.Millisecond, HeartbeatInterval: time.Hour,
		SnapshotTimeout: time.Second, SnapshotPushTimeout: time.Second, CommandPollTimeout: 5 * time.Second, HeartbeatTimeout: time.Second},
		noSnapshots{}, work, gateway.NewMasterGateway(web.URL, "c1", "", 10*time.Second))
	if err := agent.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Stop(); web.Close(); _ = srv.Stop() })
	time.Sleep(50 * time.Millisecond) // 等 Agent 的长轮询接上
	return &channelRig{cmds: operations.NewCommandService(bus, db.Command, online{}), work: work, hist: db.Command}
}

// slowLogs 日志搜索慢，其余查询各 50 毫秒
func slowLogs(slow time.Duration) func(*command.Command) time.Duration {
	return func(c *command.Command) time.Duration {
		if c.Action == command.ActionQueryLogs {
			return slow
		}
		return 50 * time.Millisecond
	}
}

func (r *channelRig) startSlowLogSearch(t *testing.T) (wait func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = r.cmds.ExecuteCommandSync(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryLogs,
			Source: command.SourceWeb, Params: command.QueryLogsParams{Query: "timeout", Kind: command.LogKindApp}.ToParams()}, 10*time.Second)
	}()
	time.Sleep(40 * time.Millisecond) // 等它被取走、开始跑
	return func() { <-done }
}

func openMap(t *testing.T, r *agentquery.Runner, since string) time.Duration {
	t.Helper()
	start := time.Now()
	if _, err := apmwindow.Fetch(context.Background(), r, "c1", command.TimeWindow{Since: since}, 30*time.Second, apmwindow.Parts{Topology: true}); err != nil {
		t.Errorf("依赖图取数: %v", err)
	}
	return time.Since(start)
}

// allBeforeSlowSearch 这一类指令都在那条慢的日志搜索结束之前就做完了。
// 比先后、不比用了多少毫秒：机器慢的时候每一步都慢，先后不变
func allBeforeSlowSearch(done []ran, action string) bool {
	var slowEnd time.Time
	for _, d := range done {
		if d.action == command.ActionQueryLogs {
			slowEnd = d.to
		}
	}
	found := false
	for _, d := range done {
		if d.action != action {
			continue
		}
		if found = true; !d.to.Before(slowEnd) {
			return false
		}
	}
	return found && !slowEnd.IsZero()
}

// 有人在搜一段很慢的日志时打开依赖图：依赖图不等它
func TestMapDoesNotWaitForSomeoneElsesSlowSearch(t *testing.T) {
	const slow = 2 * time.Second
	rig := newChannelRig(t, slowLogs(slow))
	wait := rig.startSlowLogSearch(t)
	took := openMap(t, agentquery.NewAgentQueryRunner(rig.cmds), "60m")
	wait()
	t.Logf("前面有一条 %v 的日志搜索，依赖图（两条各 50 毫秒的查询）用了 %v", slow, took.Round(time.Millisecond))
	if done, _, _ := rig.work.snapshot(); !allBeforeSlowSearch(done, command.ActionQueryTraces) {
		t.Errorf("依赖图用了 %v：在等前面那条不相干的慢查询", took)
	}
}

// 几个人同时看不同时间段的依赖图
func TestSeveralMapsAtOnce(t *testing.T) {
	rig := newChannelRig(t, slowLogs(0))
	r := agentquery.NewAgentQueryRunner(rig.cmds)
	var wg sync.WaitGroup
	start := time.Now()
	for _, since := range []string{"60m", "180m", "360m", "720m"} {
		wg.Add(1)
		go func() { defer wg.Done(); openMap(t, r, since) }()
	}
	wg.Wait()
	took := time.Since(start)
	_, maxReads, _ := rig.work.snapshot()
	t.Logf("4 个人各看一段（共 8 条各 50 毫秒的查询），全部打开用了 %v，Agent 上最多同时 %d 条", took.Round(time.Millisecond), maxReads)
	if maxReads < 2 {
		t.Errorf("用了 %v：查询在排成一串", took)
	}
}

// 写集群的指令：不等正在跑的查询；几条写之间一条一条、先后不变
func TestWritesStayOneByOneAndInOrder(t *testing.T) {
	const slow = 2 * time.Second
	rig := newChannelRig(t, slowLogs(slow))
	wait := rig.startSlowLogSearch(t)
	start := time.Now()
	names := []string{"web-1", "web-2", "web-3", "web-4"}
	var wg sync.WaitGroup
	for _, name := range names {
		resp, err := rig.cmds.CreateCommand(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionRestart,
			Source: command.SourceWeb, TargetKind: "Deployment", TargetNamespace: "shop", TargetName: name, UserID: 1})
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := rig.cmds.WaitCommandResult(context.Background(), resp.CommandID, 5*time.Second); err != nil || !res.Success {
				t.Errorf("%s: %+v %v", name, res, err)
			}
		}()
	}
	wg.Wait()
	took := time.Since(start)
	wait()
	done, _, maxWrites := rig.work.snapshot()
	var got []ran
	for _, d := range done {
		if d.action == command.ActionRestart {
			got = append(got, d)
		}
	}
	t.Logf("前面有一条 %v 的日志搜索，4 条重启（各 50 毫秒）用了 %v，最多同时 %d 条写", slow, took.Round(time.Millisecond), maxWrites)
	if maxWrites != 1 {
		t.Errorf("同时跑了 %d 条写集群的指令", maxWrites)
	}
	for i, d := range got {
		if d.name != names[i] {
			t.Errorf("第 %d 条写的是 %s，应为 %s", i+1, d.name, names[i])
		}
		if i > 0 && d.from.Before(got[i-1].to) {
			t.Errorf("%s 在 %s 做完之前就开始了", d.name, got[i-1].name)
		}
	}
	if !allBeforeSlowSearch(done, command.ActionRestart) {
		t.Errorf("写集群的指令等了 %v：在等不相干的慢查询", took)
	}
}
