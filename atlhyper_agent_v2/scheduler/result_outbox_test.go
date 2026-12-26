package scheduler

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
)

var errNotStored = &gateway.StatusError{Code: 503, Detail: "result not stored"}

// outboxScheduler 取到一条 action 的指令；Master 按 replies 逐次回应（用完后都收下）。返回执行了几次、报了几次
func outboxScheduler(action string, replies ...error) (s *Scheduler, executed, reported *int) {
	executed, reported = new(int), new(int)
	commands := []command.Command{{ID: "cmd-1", Action: action}}
	gw := &mock.MasterGateway{
		PollCommandsFn: func(context.Context, string) ([]command.Command, error) {
			out := commands
			commands = nil
			return out, nil
		},
		ReportResultFn: func(ctx context.Context, _ *command.Result) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			*reported++
			if *reported <= len(replies) {
				return replies[*reported-1]
			}
			return nil
		},
	}
	svc := &mock.CommandService{ExecuteFn: func(_ context.Context, cmd *command.Command) *command.Result {
		*executed++
		return &command.Result{CommandID: cmd.ID, Success: true}
	}}
	s = newTestScheduler(&mock.SnapshotService{}, svc, gw)
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.reportBackoff = fastBackoff()
	return s, executed, reported
}

func failures(n int, err error) []error {
	out := make([]error, n)
	for i := range out {
		out[i] = err
	}
	return out
}

// Master 没存下（503）：当场重试几次仍不行就留着，按退避再报，直到存下；指令只执行一次
func TestResultOutbox_KeepsWriteResultUntilStored(t *testing.T) {
	steps := fastBackoff().Steps
	s, executed, reported := outboxScheduler(command.ActionScale, failures(steps+2, errNotStored)...)
	defer s.cancel()
	if _, err := s.pollAndExecuteCommands("ops", s.masterGw.PollCommands); err != nil {
		t.Fatal(err)
	}
	if *reported != steps || s.outbox.size() != 1 {
		t.Fatalf("当场报 %d 次后应留着：报了 %d 次、留着 %d 条", steps, *reported, s.outbox.size())
	}
	now := time.Now()
	s.outbox.sendDue(now, s.reportHeld)
	if *reported != steps {
		t.Error("还没到点不重报")
	}
	for i := 0; i < 3; i++ {
		now = now.Add(outboxMaxDelay)
		s.outbox.sendDue(now, s.reportHeld)
	}
	if *reported != steps+3 || s.outbox.size() != 0 || *executed != 1 {
		t.Errorf("存下之后不再留：报了 %d 次、留着 %d 条、执行了 %d 次", *reported, s.outbox.size(), *executed)
	}
}

// 再报也不会收下的（历史已清理 410、不属于本集群 403、格式不合 400）：不留；协议版本或令牌被拒、连不上：留着等 Master 恢复
func TestResultOutbox_OnlyKeepsWhatCanStillBeStored(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		held int
	}{
		{"历史已清理", &gateway.StatusError{Code: 410}, 0},
		{"不属于本集群", fmt.Errorf("%w: %w", gateway.ErrMasterRejectedIdentity, &gateway.StatusError{Code: 403}), 0},
		{"格式不合", &gateway.StatusError{Code: 400}, 0},
		{"令牌无效", fmt.Errorf("%w: %w", gateway.ErrMasterRejectedIdentity, &gateway.StatusError{Code: 401}), 1},
		{"协议暂停中", gateway.ErrProtocolHold, 1},
		{"连不上", errors.New("connection refused"), 1},
		{"Master 出错", &gateway.StatusError{Code: 500}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := outboxScheduler(command.ActionRestart, failures(100, tc.err)...)
			defer s.cancel()
			if _, err := s.pollAndExecuteCommands("ops", s.masterGw.PollCommands); err != nil {
				t.Fatal(err)
			}
			if got := s.outbox.size(); got != tc.held {
				t.Errorf("留着 %d 条，期望 %d", got, tc.held)
			}
		})
	}
	// 只读指令的结果不留：等着看的人早已不等了，内容也可能很大
	s, _, _ := outboxScheduler(command.ActionGetLogs, failures(100, errNotStored)...)
	defer s.cancel()
	if _, err := s.pollAndExecuteCommands("ops", s.masterGw.PollCommands); err != nil {
		t.Fatal(err)
	}
	if s.outbox.size() != 0 {
		t.Error("只读指令的结果不该留着")
	}
}

// 有上限：间隔越来越长、到顶为止；留太久的放下；条数满了放下最早的
func TestResultOutbox_IsBounded(t *testing.T) {
	var o resultOutbox
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	tries := 0
	fail := func(*command.Result) error { tries++; return errNotStored }
	o.hold(&command.Result{CommandID: "cmd-1"}, start)
	at := start
	for o.size() > 0 && tries < 1<<16 {
		at = at.Add(o.untilNext(at))
		o.sendDue(at, fail)
	}
	if kept := at.Sub(start); kept < outboxMaxAge || kept > outboxMaxAge+outboxMaxDelay {
		t.Errorf("留了 %s，上限 %s", kept, outboxMaxAge)
	}
	if most := int(outboxMaxAge/outboxMaxDelay) + 20; tries > most {
		t.Errorf("报了 %d 次，间隔到顶之后不该超过 %d 次", tries, most)
	}
	for i := 0; i < outboxMaxItems+3; i++ {
		o.hold(&command.Result{CommandID: fmt.Sprintf("cmd-%d", i)}, start)
	}
	if o.size() != outboxMaxItems || o.items[0].result.CommandID != "cmd-3" {
		t.Errorf("满了放下最早的：%d 条，最早 %s", o.size(), o.items[0].result.CommandID)
	}
}

// 停机前把留着的再报一次（含停机打断的那一条）
func TestResultOutbox_FlushedOnStop(t *testing.T) {
	s, _, reported := outboxScheduler(command.ActionScale)
	s.cancel() // 停机恰好在执行完、回报之前
	if _, err := s.pollAndExecuteCommands("ops", s.masterGw.PollCommands); err != nil {
		t.Fatal(err)
	}
	if *reported != 0 || s.outbox.size() != 1 {
		t.Fatalf("前置条件：报不出去、留着：报 %d 留 %d", *reported, s.outbox.size())
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if *reported != 1 || s.outbox.size() != 0 {
		t.Errorf("停机前应再报一次：报 %d 留 %d", *reported, s.outbox.size())
	}
}
