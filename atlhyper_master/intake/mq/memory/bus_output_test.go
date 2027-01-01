package memory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	mq "AtlHyper/atlhyper_master/intake/mq/contract"
	"AtlHyper/model_v3/command"
)

func statusOutput(t *testing.T, bus *MemoryBus, cmdID string) string {
	t.Helper()
	st, _ := bus.GetCommandStatus(cmdID)
	if st == nil || st.Result == nil {
		t.Fatalf("%s 应还在状态里且带结论：%+v", cmdID, st)
	}
	return st.Result.Output
}

// 结果比等待方先到：等待方照常拿到完整输出一次；取走后状态里只留结论
func TestWaitCommandResult_EarlyResultTakenOnceThenOutputReleased(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")
	if _, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true, Output: "logs"}); err != nil {
		t.Fatal(err)
	}
	got, err := bus.WaitCommandResult(context.Background(), "cmd-1", time.Second)
	if err != nil || got == nil || got.Output != "logs" {
		t.Fatalf("先到的结果应拿到完整输出：%+v %v", got, err)
	}
	if out := statusOutput(t, bus, "cmd-1"); out != "" {
		t.Errorf("取走后状态里不应再有输出：%q", out)
	}
	if st, _ := bus.GetCommandStatus("cmd-1"); !st.Result.Success || st.Status != command.StatusSuccess {
		t.Errorf("结论要保留：%+v", st)
	}
	if got.Output != "logs" {
		t.Errorf("已交给等待方的结果不能被改：%q", got.Output)
	}
}

// 先等、后到：等待方拿到完整输出；取走后状态里只留结论
func TestWaitCommandResult_WaitThenResultOutputReleased(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")
	got := make(chan *command.Result, 1)
	go func() {
		r, _ := bus.WaitCommandResult(context.Background(), "cmd-1", 2*time.Second)
		got <- r
	}()
	time.Sleep(20 * time.Millisecond)
	if _, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true, Output: "logs"}); err != nil {
		t.Fatal(err)
	}
	if r := <-got; r == nil || r.Output != "logs" {
		t.Fatalf("等待方应拿到完整输出：%+v", r)
	}
	if out := statusOutput(t, bus, "cmd-1"); out != "" {
		t.Errorf("取走后状态里不应再有输出：%q", out)
	}
}

// 等待方取消或超时后结果才到：没人取走，输出照旧留到 5 分钟清理
func TestWaitCommandResult_NobodyTookKeepsOutputUntilCleanup(t *testing.T) {
	cases := map[string]func(bus *MemoryBus) error{
		"取消": func(bus *MemoryBus) error {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err := bus.WaitCommandResult(ctx, "cmd-1", time.Second)
			if !errors.Is(err, context.Canceled) {
				return fmt.Errorf("取消：%v", err)
			}
			return nil
		},
		"取走后超时": func(bus *MemoryBus) error {
			if cmd, err := bus.WaitCommand(context.Background(), "c1", mq.TopicOps, time.Second); err != nil || cmd == nil {
				return fmt.Errorf("取指令：%v %v", cmd, err)
			}
			_, err := bus.WaitCommandResult(context.Background(), "cmd-1", 10*time.Millisecond)
			if !errors.Is(err, mq.ErrWaitTimeout) {
				return fmt.Errorf("超时：%v", err)
			}
			return nil
		},
	}
	for name, wait := range cases {
		t.Run(name, func(t *testing.T) {
			bus := NewMemoryBus()
			enqueued(t, bus, "c1", "cmd-1")
			if err := wait(bus); err != nil {
				t.Fatal(err)
			}
			if _, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true, Output: "logs"}); err != nil {
				t.Fatal(err)
			}
			if out := statusOutput(t, bus, "cmd-1"); out != "logs" {
				t.Errorf("没人取走的结果照旧保留：%q", out)
			}
			bus.cleanup(time.Now().Add(FinishedRetention - time.Minute))
			if st, _ := bus.GetCommandStatus("cmd-1"); st == nil {
				t.Error("没到保留期不应清掉")
			}
			bus.cleanup(time.Now().Add(FinishedRetention + time.Minute))
			if st, _ := bus.GetCommandStatus("cmd-1"); st != nil {
				t.Errorf("过了保留期应清掉：%+v", st)
			}
		})
	}
}

// 32 条各 1 MiB 的结果并发等、并发到：每个等待方拿到完整输出；全部取走后状态里合计保留的输出为 0
func TestWaitCommandResult_LargeResultsReleasedAfterTaken(t *testing.T) {
	const n, size = 32, 1 << 20
	bus := NewMemoryBus()
	big := strings.Repeat("x", size)
	for i := 0; i < n; i++ {
		enqueued(t, bus, "c1", fmt.Sprintf("cmd-%d", i))
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("cmd-%d", i)
		wg.Add(2)
		go func() {
			defer wg.Done()
			r, err := bus.WaitCommandResult(context.Background(), id, 5*time.Second)
			if err != nil || r == nil || len(r.Output) != size {
				errs <- fmt.Errorf("%s：等待方没拿到完整输出（%v）", id, err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := bus.AckCommand("c1", id, &command.Result{CommandID: id, Success: true, Output: big}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	retained := 0
	for i := 0; i < n; i++ {
		retained += len(statusOutput(t, bus, fmt.Sprintf("cmd-%d", i)))
	}
	if retained != 0 {
		t.Errorf("全部取走后状态里合计还留着 %d 字节输出，期望 0", retained)
	}
}

// 同一条结果回报两次：以第一次为准，第二次不改状态、不改结论
func TestAckCommand_DuplicateReportKeepsFirst(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")
	if _, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true}); err != nil {
		t.Fatal(err)
	}
	first, _ := bus.GetCommandStatus("cmd-1")
	kept, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: false, Error: "again", Output: "again"})
	if err != nil {
		t.Fatal(err)
	}
	if kept == nil || !kept.Success || kept.Error != "" {
		t.Errorf("重复回报返回采纳的第一次的结论（调用方据此写历史）：%+v", kept)
	}
	if got, _ := bus.AckCommand("c1", "cmd-gone", &command.Result{CommandID: "cmd-gone", Success: false}); got == nil || got.Success {
		t.Errorf("队列里没有这条指令：返回这一次的：%+v", got)
	}
	st, _ := bus.GetCommandStatus("cmd-1")
	if st.Status != command.StatusSuccess || !st.Result.Success || st.Result.Output != "" || *st.FinishedAt != *first.FinishedAt {
		t.Errorf("重复回报不应改掉第一次的结果：%+v %+v", st, st.Result)
	}
}
