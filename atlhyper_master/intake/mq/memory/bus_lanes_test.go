package memory

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	mq "AtlHyper/atlhyper_master/intake/mq/contract"
	"AtlHyper/model_v3/command"
)

func enqueueAction(t *testing.T, bus *MemoryBus, clusterID, cmdID, action string) error {
	t.Helper()
	return bus.EnqueueCommand(clusterID, mq.TopicOps, &command.Command{ID: cmdID, ClusterID: clusterID, Action: action})
}

func takeOrder(t *testing.T, bus *MemoryBus, clusterID string, n int) []string {
	t.Helper()
	var got []string
	for range n {
		cmd, err := bus.WaitCommand(context.Background(), clusterID, mq.TopicOps, time.Millisecond)
		if err != nil || cmd == nil {
			t.Fatalf("取第 %d 条：%v %v", len(got)+1, cmd, err)
		}
		got = append(got, cmd.ID)
	}
	return got
}

// 排着的观测查询再多，操作（重启、扩缩、读日志）也排在它们前面；操作之间、查询之间各自先来先取
func TestWaitCommand_OperationsAheadOfQueries(t *testing.T) {
	bus := NewMemoryBus()
	for _, c := range []struct{ id, action string }{
		{"q1", command.ActionQueryTraces},
		{"q2", command.ActionCheckConformance},
		{"restart", command.ActionRestart},
		{"q3", command.ActionQueryLogs},
		{"scale", command.ActionScale},
		{"logs", command.ActionGetLogs},
	} {
		if err := enqueueAction(t, bus, "c1", c.id, c.action); err != nil {
			t.Fatal(err)
		}
	}
	got := fmt.Sprint(takeOrder(t, bus, "c1", 6))
	if want := "[restart scale logs q1 q2 q3]"; got != want {
		t.Fatalf("取的顺序 %s，want %s", got, want)
	}
}

// 正常使用：没有查询排着时，操作照常先来先取
func TestWaitCommand_OperationsFIFOWithoutQueries(t *testing.T) {
	bus := NewMemoryBus()
	for _, id := range []string{"a", "b", "c"} {
		if err := enqueueAction(t, bus, "c1", id, command.ActionRestart); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprint(takeOrder(t, bus, "c1", 3)); got != "[a b c]" {
		t.Fatalf("取的顺序 %s", got)
	}
}

// 一个集群排着的观测查询有上限：满了再来的查询入不了队（ErrQueryBacklogFull，同时是 ErrQueueFull），
// 操作照常入队；被取走一条后又能排；别的集群不受影响
func TestEnqueueCommand_QueryBacklogCapped(t *testing.T) {
	bus := NewMemoryBus()
	for i := range mq.MaxQueuedQueries {
		if err := enqueueAction(t, bus, "c1", fmt.Sprintf("q%d", i), command.ActionQueryTraces); err != nil {
			t.Fatalf("第 %d 条查询：%v", i+1, err)
		}
	}
	err := enqueueAction(t, bus, "c1", "over", command.ActionQueryMetrics)
	if !errors.Is(err, mq.ErrQueryBacklogFull) || !errors.Is(err, mq.ErrQueueFull) {
		t.Fatalf("排满后再来的查询：%v，want ErrQueryBacklogFull", err)
	}
	if st, _ := bus.GetCommandStatus("over"); st != nil {
		t.Fatalf("没入队的查询不应留状态：%+v", st)
	}
	if err := enqueueAction(t, bus, "c1", "restart", command.ActionRestart); err != nil {
		t.Fatalf("查询排满时操作照常入队：%v", err)
	}
	if err := enqueueAction(t, bus, "c2", "other", command.ActionQueryTraces); err != nil {
		t.Fatalf("别的集群不受影响：%v", err)
	}
	if got := takeOrder(t, bus, "c1", 2); got[0] != "restart" {
		t.Fatalf("操作先取：%v", got)
	}
	if err := enqueueAction(t, bus, "c1", "again", command.ActionQueryTraces); err != nil {
		t.Fatalf("取走一条查询后又能排：%v", err)
	}
}

// 撤回排着的查询（等结果超时）后名额让出来
func TestEnqueueCommand_WithdrawnQueryFreesBacklog(t *testing.T) {
	bus := NewMemoryBus()
	for i := range mq.MaxQueuedQueries {
		if err := enqueueAction(t, bus, "c1", fmt.Sprintf("q%d", i), command.ActionQueryTraces); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bus.WaitCommandResult(context.Background(), "q0", time.Millisecond); !errors.Is(err, mq.ErrNotDelivered) {
		t.Fatalf("没被取走的应撤回：%v", err)
	}
	if err := enqueueAction(t, bus, "c1", "next", command.ActionQueryTraces); err != nil {
		t.Fatalf("撤回后名额让出：%v", err)
	}
}
