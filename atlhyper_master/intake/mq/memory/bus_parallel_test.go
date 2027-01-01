package memory

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	mq "AtlHyper/atlhyper_master/intake/mq/contract"
	"AtlHyper/model_v3/command"
)

// 几条长轮询同时等：一条指令只给一个，来几条就有几条被取走（不会有排着却没人醒来取的）
func TestWaitCommand_ManyTakersEachCommandOnce(t *testing.T) {
	bus := NewMemoryBus()
	const n = 400
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	got := map[string]int{}
	all := make(chan struct{})
	var wg sync.WaitGroup
	for _, take := range []string{mq.TakeOpsReads, mq.TakeOpsReads, mq.TakeOpsReads, mq.TakeOpsWrites, mq.TopicOps, mq.TakeAIReads, mq.TakeAIWrites} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				cmd, err := bus.WaitCommand(ctx, "c1", take, time.Minute)
				if err != nil {
					return
				}
				mu.Lock()
				got[cmd.ID]++
				if len(got) == n {
					close(all)
				}
				mu.Unlock()
			}
		}()
	}
	actions := []string{command.ActionQueryTraces, command.ActionRestart, command.ActionGetLogs, command.ActionScale}
	for i := range n {
		topic := mq.TopicOps
		if i%5 == 0 {
			topic = mq.TopicAI
		}
		cmd := &command.Command{ID: fmt.Sprint(i), ClusterID: "c1", Action: actions[i%len(actions)]}
		for bus.EnqueueCommand("c1", topic, cmd) != nil { // 查询排满了：等取走几条
			time.Sleep(time.Millisecond)
		}
	}
	select {
	case <-all:
	case <-time.After(5 * time.Second):
		mu.Lock()
		t.Errorf("还有 %d 条没人取", n-len(got))
		mu.Unlock()
	}
	cancel()
	wg.Wait()
	for id, times := range got {
		if times != 1 {
			t.Errorf("指令 %s 给了 %d 次", id, times)
		}
	}
}

// 只读的另有人在取时，主循环只拿到会改集群的；不分开取的（旧版 Agent）都拿到，会改集群的在前
func TestWaitCommand_TakeOneKind(t *testing.T) {
	fill := func() *MemoryBus {
		bus := NewMemoryBus()
		for _, c := range []struct{ id, action string }{{"traces", command.ActionQueryTraces}, {"logs", command.ActionGetLogs},
			{"restart", command.ActionRestart}, {"scale", command.ActionScale}, {"unknown", "something_new"}} {
			if err := enqueueAction(t, bus, "c1", c.id, c.action); err != nil {
				t.Fatal(err)
			}
		}
		return bus
	}
	drain := func(bus *MemoryBus, take string) (ids []string) {
		for {
			cmd, err := bus.WaitCommand(context.Background(), "c1", take, time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			if cmd == nil {
				return ids
			}
			ids = append(ids, cmd.ID)
		}
	}
	bus := fill()
	if got := drain(bus, mq.TakeOpsWrites); !slices.Equal(got, []string{"restart", "scale", "unknown"}) {
		t.Errorf("只取会改集群的：%v", got)
	}
	if got := drain(bus, mq.TakeOpsReads); !slices.Equal(got, []string{"logs", "traces"}) {
		t.Errorf("只取只读的：%v", got)
	}
	if got := drain(fill(), mq.TopicOps); !slices.Equal(got, []string{"restart", "scale", "unknown", "logs", "traces"}) {
		t.Errorf("整个话题：%v", got)
	}
}

// 取出来没能交出去的，放回它自己那一类的最前面
func TestReturnCommand_BackToItsOwnQueue(t *testing.T) {
	for _, take := range []string{mq.TopicOps, mq.TakeOpsWrites} {
		bus := NewMemoryBus()
		for _, id := range []string{"w1", "w2"} {
			if err := enqueueAction(t, bus, "c1", id, command.ActionRestart); err != nil {
				t.Fatal(err)
			}
		}
		cmd, _ := bus.WaitCommand(context.Background(), "c1", take, time.Millisecond)
		if err := bus.ReturnCommand("c1", take, cmd); err != nil {
			t.Fatal(err)
		}
		if got, _ := bus.WaitCommand(context.Background(), "c1", mq.TakeOpsReads, time.Millisecond); got != nil {
			t.Errorf("%s：会改集群的放进了只读那一类：%s", take, got.ID)
		}
		if got := fmt.Sprint(takeOrder(t, bus, "c1", 2)); got != "[w1 w2]" {
			t.Errorf("%s：放回后的先后 %s", take, got)
		}
	}
}

// 取得再快、回报得再快，等结果的一方也等得到（状态先于排队记下）
func TestEnqueueCommand_ResultFasterThanBookkeeping(t *testing.T) {
	bus := NewMemoryBus()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for {
			cmd, err := bus.WaitCommand(ctx, "c1", mq.TakeOpsReads, time.Minute)
			if err != nil {
				return
			}
			_, _ = bus.AckCommand("c1", cmd.ID, &command.Result{CommandID: cmd.ID, Success: true})
		}
	}()
	for i := range 3000 {
		id := fmt.Sprint(i)
		if err := enqueueAction(t, bus, "c1", id, command.ActionQueryTraces); err != nil {
			t.Fatal(err)
		}
		if _, err := bus.WaitCommandResult(context.Background(), id, 500*time.Millisecond); err != nil {
			t.Fatalf("第 %d 条：%v", i, err)
		}
	}
}

// 取写指令的与取只读指令的同时在等：来一条查询，等它的那一条马上醒，不会只叫醒了另一条
func TestWaitCommand_WakesTheRightTaker(t *testing.T) {
	bus := NewMemoryBus()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for range 3 { // 几条取写指令的先排在等的前面
		go func() {
			for ctx.Err() == nil {
				_, _ = bus.WaitCommand(ctx, "c1", mq.TakeOpsWrites, time.Minute)
			}
		}()
	}
	time.Sleep(10 * time.Millisecond)
	for i := range 20 {
		got := make(chan *command.Command, 1)
		go func() {
			cmd, _ := bus.WaitCommand(ctx, "c1", mq.TakeOpsReads, 10*time.Second)
			got <- cmd
		}()
		time.Sleep(2 * time.Millisecond)
		start := time.Now()
		if err := enqueueAction(t, bus, "c1", fmt.Sprint(i), command.ActionQueryTraces); err != nil {
			t.Fatal(err)
		}
		if cmd := <-got; cmd == nil || time.Since(start) > 5*time.Second { // 没被叫醒时要等满 10 秒
			t.Fatalf("第 %d 条查询等了 %v 才被取走：%v", i, time.Since(start), cmd)
		}
	}
}
