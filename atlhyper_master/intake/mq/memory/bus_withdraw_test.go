package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq/contract"
	"AtlHyper/model_v3/command"
)

// 撤回的指令不再交出去，等结果的一方立刻得到「被撤回」，不等到超时；先撤后等也一样。已有结果的不动
func TestWithdrawCommand_WakesWaiter(t *testing.T) {
	bus := NewMemoryBus()
	enqueue := func(id string) {
		t.Helper()
		if err := bus.EnqueueCommand("c1", contract.TopicOps, &command.Command{ID: id, ClusterID: "c1", Action: command.ActionRestart, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	enqueue("cmd-1")
	waited := make(chan error, 1)
	go func() {
		_, err := bus.WaitCommandResult(context.Background(), "cmd-1", time.Minute)
		waited <- err
	}()
	bus.WithdrawCommand("cmd-1")
	if err := <-waited; !errors.Is(err, contract.ErrWithdrawn) {
		t.Errorf("等待方：%v", err)
	}
	if _, err := bus.WaitCommandResult(context.Background(), "cmd-1", time.Minute); !errors.Is(err, contract.ErrWithdrawn) {
		t.Errorf("撤回之后才来等：%v", err)
	}
	if cmd, _ := bus.WaitCommand(context.Background(), "c1", contract.TopicOps, time.Millisecond); cmd != nil {
		t.Errorf("撤回的还交出去：%+v", cmd)
	}
	enqueue("cmd-2")
	if _, err := bus.AckCommand("c1", "cmd-2", &command.Result{CommandID: "cmd-2", Success: true}); err != nil {
		t.Fatal(err)
	}
	bus.WithdrawCommand("cmd-2")
	if st, _ := bus.GetCommandStatus("cmd-2"); st.Status != command.StatusSuccess {
		t.Errorf("已有结果的不动：%s", st.Status)
	}
}

// 取出来没交成的放回最前：下一次先取到它，状态回到等待中
func TestReturnCommand_GoesBackToFront(t *testing.T) {
	bus := NewMemoryBus()
	for _, id := range []string{"first", "second"} {
		if err := bus.EnqueueCommand("c1", contract.TopicOps, &command.Command{ID: id, ClusterID: "c1", Action: command.ActionRestart, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	cmd, _ := bus.WaitCommand(context.Background(), "c1", contract.TopicOps, time.Millisecond)
	if err := bus.ReturnCommand("c1", contract.TopicOps, cmd); err != nil {
		t.Fatal(err)
	}
	if st, _ := bus.GetCommandStatus("first"); st.Status != command.StatusPending || st.StartedAt != nil {
		t.Errorf("放回之后：%+v", st)
	}
	if again, _ := bus.WaitCommand(context.Background(), "c1", contract.TopicOps, time.Millisecond); again == nil || again.ID != "first" {
		t.Errorf("下一次先取到放回的：%+v", again)
	}
}
