package memory

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	mq "AtlHyper/atlhyper_master_v2/mq/contract"
	"AtlHyper/model_v3/command"
)

func enqueued(t *testing.T, bus *MemoryBus, clusterID, cmdID string) {
	t.Helper()
	if err := bus.EnqueueCommand(clusterID, "ops", &command.Command{ID: cmdID, ClusterID: clusterID}); err != nil {
		t.Fatal(err)
	}
}

// 只有指令所属的集群能回报它的结果；别的集群回报时不写入、原指令保持未完成。
func TestAckCommand_OnlyOwningClusterMayAck(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")

	_, err := bus.AckCommand("c2", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true, Output: "forged"})
	if !errors.Is(err, command.ErrNotOwnedByCluster) {
		t.Fatalf("别的集群回报应返回 ErrNotOwnedByCluster，实际 %v", err)
	}
	status, _ := bus.GetCommandStatus("cmd-1")
	if status == nil || status.Result != nil || status.Status != command.StatusPending {
		t.Fatalf("被拒绝的回报不应改变指令状态，实际 %+v", status)
	}

	if _, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true}); err != nil {
		t.Fatalf("所属集群回报失败: %v", err)
	}
	status, _ = bus.GetCommandStatus("cmd-1")
	if status == nil || status.Status != command.StatusSuccess {
		t.Fatalf("所属集群回报后应为成功，实际 %+v", status)
	}
}

// 集群参数为空表示不核对归属：Master 自己判定指令过期时这样调用。
func TestAckCommand_EmptyClusterSkipsOwnershipCheck(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")

	if _, err := bus.AckCommand("", "cmd-1", &command.Result{CommandID: "cmd-1", Success: false, Error: "expired"}); err != nil {
		t.Fatalf("不核对归属时应成功，实际 %v", err)
	}
}

// 话题只有 ops / ai 两个：别的话题不建队列
func TestEnqueueCommand_RejectsUnknownTopic(t *testing.T) {
	bus := NewMemoryBus()
	err := bus.EnqueueCommand("c1", "anything", &command.Command{ID: "x", ClusterID: "c1"})
	if !errors.Is(err, mq.ErrUnknownTopic) {
		t.Fatalf("err = %v, want ErrUnknownTopic", err)
	}
	if _, err := bus.WaitCommand(context.Background(), "c1", "anything", time.Millisecond); !errors.Is(err, mq.ErrUnknownTopic) {
		t.Fatalf("WaitCommand err = %v, want ErrUnknownTopic", err)
	}
	if len(bus.queues) != 0 {
		t.Errorf("未知话题不应建队列，实际 %d 个", len(bus.queues))
	}
}

// 单个队列有长度上限：没人取的指令不会无限堆积
func TestEnqueueCommand_QueueFull(t *testing.T) {
	bus := NewMemoryBus()
	bus.maxQueueLen = 2
	enqueued(t, bus, "c1", "a")
	enqueued(t, bus, "c1", "b")
	err := bus.EnqueueCommand("c1", mq.TopicOps, &command.Command{ID: "c", ClusterID: "c1"})
	if !errors.Is(err, mq.ErrQueueFull) {
		t.Fatalf("err = %v, want ErrQueueFull", err)
	}
	if status, _ := bus.GetCommandStatus("c"); status != nil {
		t.Error("没入队的指令不应留下状态记录")
	}
}

// 清理：空闲的空队列删掉；一直没完成的状态记录过了上限也删掉（取不到结果的指令不会永远占着内存）
func TestCleanup_IdleQueuesAndStaleStatuses(t *testing.T) {
	bus := NewMemoryBus()
	now := time.Now()

	// 空队列：被长轮询建出来后没人再用
	if _, err := bus.WaitCommand(context.Background(), "ghost", mq.TopicOps, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	// 有指令、但一直没被取走
	enqueued(t, bus, "c1", "stuck")

	bus.cleanup(now.Add(bus.idleQueueTTL + time.Minute))
	if _, ok := bus.queues[queueKey("ghost", mq.TopicOps)]; ok {
		t.Error("空闲的空队列应被删除")
	}
	if _, ok := bus.queues[queueKey("c1", mq.TopicOps)]; !ok {
		t.Error("还有指令的队列不应被删除")
	}

	bus.cleanup(now.Add(bus.staleStatusTTL + time.Minute))
	if status, _ := bus.GetCommandStatus("stuck"); status != nil {
		t.Error("超过上限仍未完成的状态记录应被删除")
	}
}

// 等不到结果是「超时」，不是「没有结果」：返回明确的错误，不返回 (nil, nil)
func TestWaitCommandResult_TimeoutIsAnError(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")
	result, err := bus.WaitCommandResult(context.Background(), "cmd-1", 10*time.Millisecond)
	if result != nil {
		t.Fatalf("超时不应有结果，实际 %+v", result)
	}
	if !errors.Is(err, mq.ErrWaitTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want ErrWaitTimeout（同时是 DeadlineExceeded）", err)
	}
}

// 结果在「查一次状态」与「登记等待」之间到达时也不能丢：等待方应立刻拿到结果，而不是等到超时
func TestWaitCommandResult_NoLostWakeup(t *testing.T) {
	bus := NewMemoryBus()
	for i := 0; i < 500; i++ {
		id := fmt.Sprintf("cmd-%d", i)
		enqueued(t, bus, "c1", id)
		got := make(chan error, 1)
		go func() {
			_, err := bus.WaitCommandResult(context.Background(), id, time.Second)
			got <- err
		}()
		if _, err := bus.AckCommand("c1", id, &command.Result{CommandID: id, Success: true}); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-got:
			if err != nil {
				t.Fatalf("第 %d 次：等待返回错误 %v（结果丢了）", i, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("第 %d 次：等待没有返回", i)
		}
	}
}

// 查到的状态是当时的快照：之后 Agent 回报结果不会改写调用方手里的对象
// （HTTP 处理函数在锁外读字段，与回报并发时不能读到写了一半的状态）。
func TestGetCommandStatus_ReturnsSnapshot(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")

	before, _ := bus.GetCommandStatus("cmd-1")
	if _, err := bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true}); err != nil {
		t.Fatal(err)
	}
	if before.Status != command.StatusPending || before.Result != nil || before.FinishedAt != nil {
		t.Fatalf("先前查到的状态被回报改写了: %+v", before)
	}
	after, _ := bus.GetCommandStatus("cmd-1")
	if after.Status != command.StatusSuccess {
		t.Fatalf("回报后再查应为成功，实际 %+v", after)
	}
}

// 轮询与回报并发：配合 -race 运行
func TestGetCommandStatus_ConcurrentWithAck(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			if s, _ := bus.GetCommandStatus("cmd-1"); s != nil {
				_ = s.Status
				_ = s.Result
				_ = s.FinishedAt
			}
		}
	}()
	_, _ = bus.AckCommand("c1", "cmd-1", &command.Result{CommandID: "cmd-1", Success: true})
	<-done
}

// 等到上限还没被 Agent 取走的指令要撤回：否则 Agent 回来后照样执行，调用方却已当成失败
func TestWaitCommandResult_TimeoutWithdrawsUndelivered(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")
	_, err := bus.WaitCommandResult(context.Background(), "cmd-1", 10*time.Millisecond)
	if !errors.Is(err, mq.ErrNotDelivered) || !errors.Is(err, mq.ErrWaitTimeout) {
		t.Fatalf("没取走：err = %v，要 ErrNotDelivered（同时是 ErrWaitTimeout）", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if cmd, _ := bus.WaitCommand(ctx, "c1", mq.TopicOps, 10*time.Millisecond); cmd != nil {
		t.Fatalf("撤回的指令不应再交给 Agent：%+v", cmd)
	}
	if st, _ := bus.GetCommandStatus("cmd-1"); st == nil || st.Status != command.StatusTimeout {
		t.Errorf("撤回的指令记为超时：%+v", st)
	}
}

// 已经被取走、结果没回来：不能撤回，返回的是普通超时（不知道执行没执行）
func TestWaitCommandResult_TimeoutAfterDeliveryIsUnknown(t *testing.T) {
	bus := NewMemoryBus()
	enqueued(t, bus, "c1", "cmd-1")
	if cmd, err := bus.WaitCommand(context.Background(), "c1", mq.TopicOps, time.Second); err != nil || cmd == nil {
		t.Fatalf("取指令：%v %v", cmd, err)
	}
	_, err := bus.WaitCommandResult(context.Background(), "cmd-1", 10*time.Millisecond)
	if !errors.Is(err, mq.ErrWaitTimeout) || errors.Is(err, mq.ErrNotDelivered) {
		t.Fatalf("取走后超时：err = %v", err)
	}
}
