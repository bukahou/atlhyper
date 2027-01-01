package machines

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/model_v3/agentproto"
)

func batchOf(id, machine string, size int) agentproto.MachineBatch {
	return agentproto.MachineBatch{ID: id, MachineID: machine, MachineName: machine, Signal: agentproto.SignalMetrics, Body: make([]byte, size)}
}

// sending 放一批进去，回音到了送进返回的通道
func sending(ctx context.Context, r *relay, cluster string, batch agentproto.MachineBatch) <-chan string {
	out := make(chan string, 1)
	go func() { out <- r.send(ctx, cluster, batch) }()
	synctest.Wait()
	return out
}

func ids(batches []agentproto.MachineBatch) string {
	var out []string
	for _, b := range batches {
		out = append(out, b.ID)
	}
	return fmt.Sprint(out)
}

func receipt(id, outcome string) []agentproto.MachineReceipt {
	return []agentproto.MachineReceipt{{ID: id, Outcome: outcome}}
}

// Station 说存下了，机器那边才得到存下了；取走不算
func TestRelay_OnlyStoredWhenStationSays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		for _, outcome := range []string{agentproto.OutcomeStored, agentproto.OutcomeRefused, agentproto.OutcomeLater, "???"} {
			got := sending(t.Context(), r, "c1", batchOf("b1", "m1", 10))
			if taken := ids(r.take(t.Context(), "c1")); taken != "[b1]" {
				t.Fatalf("取到 %s", taken)
			}
			synctest.Wait()
			select {
			case early := <-got:
				t.Fatalf("取走还没有回音就说 %q", early)
			default:
			}
			r.settle("c2", receipt("b1", agentproto.OutcomeStored)) // 别的集群说的不算
			r.settle("c1", receipt("b9", agentproto.OutcomeStored))
			r.settle("c1", receipt("b1", outcome))
			want := outcome
			if outcome == "???" {
				want = agentproto.OutcomeLater
			}
			if answer := <-got; answer != want {
				t.Errorf("Station 说 %q，机器得到 %q", outcome, answer)
			}
			r.settle("c1", receipt("b1", outcome)) // 再说一遍没有事
		}
		if c := r.clusters["c1"]; len(c.waiting)+len(c.taken) != 0 {
			t.Errorf("还留着 %d 批等的、%d 批取走的", len(c.waiting), len(c.taken))
		}
	})
}

// 没人取、取走了没有回音、机器自己断了：都不说存下了，也都不留着
func TestRelay_WithoutReceipt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		started := time.Now()
		untaken := sending(t.Context(), r, "c1", batchOf("b1", "m1", 10))
		if got := <-untaken; got != agentproto.OutcomeLater || time.Since(started) != defaultReceiptLimit {
			t.Errorf("没人取：%q，等了 %s", got, time.Since(started))
		}
		lost := sending(t.Context(), r, "c1", batchOf("b2", "m1", 10))
		r.take(t.Context(), "c1")
		if got := <-lost; got != agentproto.OutcomeLater {
			t.Errorf("取走了没有回音：%q", got)
		}
		r.settle("c1", receipt("b2", agentproto.OutcomeStored)) // 回音来晚了

		ctx, hangUp := context.WithCancel(t.Context())
		gone := sending(ctx, r, "c1", batchOf("b3", "m1", 10))
		hangUp()
		if got := <-gone; got != agentproto.OutcomeLater {
			t.Errorf("机器断了：%q", got)
		}
		stopping := sending(t.Context(), r, "c1", batchOf("b4", "m1", 10))
		close(r.draining)
		if got := <-stopping; got != agentproto.OutcomeLater {
			t.Errorf("主控要停了：%q", got)
		}
		synctest.Wait()
		if c := r.clusters["c1"]; len(c.waiting)+len(c.taken) != 0 {
			t.Errorf("还留着 %d 批等的、%d 批取走的", len(c.waiting), len(c.taken))
		}
	})
}

// 先来的先走；一次取不完的下一次接着取，再大的一批也取得走
func TestRelay_TakeInOrderWithinLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		for i, size := range []int{maxTakeBytes + 1, 10, maxTakeBytes - 10, 1} {
			sending(t.Context(), r, "c1", batchOf(fmt.Sprintf("b%d", i), "m1", size))
		}
		for _, want := range []string{"[b0]", "[b1 b2]", "[b3]"} {
			if got := ids(r.take(t.Context(), "c1")); got != want {
				t.Errorf("取到 %s，要 %s", got, want)
			}
		}
		for i := range maxTakeBatches + 1 {
			sending(t.Context(), r, "c1", batchOf(fmt.Sprintf("n%d", i), "m1", 1))
		}
		if got := len(r.take(t.Context(), "c1")); got != maxTakeBatches {
			t.Errorf("一次取了 %d 批", got)
		}
		time.Sleep(time.Minute) // 等的都到时候走掉
	})
}

// 挂着等的时候来了就马上带走；没有时等到时候空手回去；别的集群的取不到
func TestRelay_TakeWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		started := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		if got := r.take(ctx, "c1"); len(got) != 0 || time.Since(started) != 20*time.Second {
			t.Errorf("没有时：%v，等了 %s", got, time.Since(started))
		}
		taken := make(chan string, 1)
		go func() { taken <- ids(r.take(t.Context(), "c1")) }()
		synctest.Wait()
		sending(t.Context(), r, "c2", batchOf("other", "m9", 1))
		time.Sleep(time.Second)
		sending(t.Context(), r, "c1", batchOf("b1", "m1", 1))
		if got := <-taken; got != "[b1]" {
			t.Errorf("取到 %s", got)
		}
		time.Sleep(time.Minute)
	})
}

// 收之前先占位：没有 Station 在取的不收；合计、一个集群、一台机器各有上限，放开之后又收得下
func TestRelay_Reserve(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		if _, err := r.reserve("c1", "m1", agentproto.SignalMetrics, 1); !errors.Is(err, errNoStation) {
			t.Errorf("没有 Station 来取过：%v", err)
		}
		polled := func(cluster string) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			r.take(ctx, cluster)
		}
		for _, c := range []string{"c1", "c2", "c3"} {
			polled(c)
		}
		mustReserve := func(cluster, machine string, size int64) func() {
			t.Helper()
			release, err := r.reserve(cluster, machine, agentproto.SignalMetrics, size)
			if err != nil {
				t.Fatalf("%s %s %d：%v", cluster, machine, size, err)
			}
			return release
		}
		refused := func(what, cluster, machine string, size int64) {
			t.Helper()
			if _, err := r.reserve(cluster, machine, agentproto.SignalMetrics, size); !errors.Is(err, errTooMuchHeld) {
				t.Errorf("%s：%v", what, err)
			}
		}
		release := mustReserve("c1", "m1", maxHeldPerMachine)
		refused("一台机器占满了", "c1", "m1", 1)
		release()
		release() // 放两遍只算一遍
		mustReserve("c1", "m1", maxHeldPerMachine)
		for i := range maxHeldPerCluster/maxHeldPerMachine - 1 {
			mustReserve("c1", fmt.Sprint("x", i), maxHeldPerMachine)
		}
		refused("一个集群占满了", "c1", "m9", 1)
		for i := range maxHeldPerCluster / maxHeldPerMachine {
			mustReserve("c2", fmt.Sprint("y", i), maxHeldPerMachine)
		}
		refused("合计满了", "c3", "m9", 1)

		time.Sleep(stationGoneAfter + time.Second)
		if _, err := r.reserve("c3", "m1", agentproto.SignalMetrics, 1); !errors.Is(err, errNoStation) {
			t.Errorf("Station 不来取了：%v", err)
		}
	})
}

// 日志再多，指标照样收得下、先被取走：一台机器上各占各的，一个集群与合计里日志只用得到一半
func TestRelay_LogsDoNotCrowdOutMetrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		for _, c := range []string{"c1", "c2", "c3"} {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			r.take(ctx, c)
			cancel()
		}
		reserve := func(cluster, machine, signal string) error {
			_, err := r.reserve(cluster, machine, signal, maxHeldPerMachine)
			return err
		}
		full := maxHeldPerCluster / maxHeldPerMachine
		for i := range full / 2 {
			if err := reserve("c1", fmt.Sprint("m", i), agentproto.SignalLogs); err != nil {
				t.Fatalf("第 %d 台的日志：%v", i, err)
			}
		}
		if err := reserve("c1", "m9", agentproto.SignalLogs); !errors.Is(err, errTooMuchHeld) {
			t.Errorf("日志占过了一个集群的一半：%v", err)
		}
		for i := range full / 2 {
			if err := reserve("c1", fmt.Sprint("m", i), agentproto.SignalMetrics); err != nil {
				t.Errorf("第 %d 台的指标收不下了：%v", i, err)
			}
		}
		for i := range full / 2 {
			if err := reserve("c2", fmt.Sprint("m", i), agentproto.SignalLogs); err != nil {
				t.Fatalf("别的集群的日志：%v", err)
			}
		}
		if err := reserve("c3", "m1", agentproto.SignalLogs); !errors.Is(err, errTooMuchHeld) {
			t.Errorf("日志占过了合计的一半：%v", err)
		}
		if err := reserve("c3", "m1", agentproto.SignalMetrics); err != nil {
			t.Errorf("指标收不下了：%v", err)
		}

		for i, signal := range []string{agentproto.SignalLogs, agentproto.SignalLogs, agentproto.SignalMetrics, agentproto.SignalMetrics} {
			b := batchOf(fmt.Sprintf("b%d", i), "m1", 10)
			b.Signal = signal
			sending(t.Context(), r, "c1", b)
		}
		if got := ids(r.take(t.Context(), "c1")); got != "[b2 b3 b0 b1]" {
			t.Errorf("取到 %s", got)
		}
		time.Sleep(time.Minute)
	})
}

// 从什么时候起一直有 Station 在取：中间隔一小会儿不算断；断了再来的从再来的时刻算
func TestRelay_OpenSince(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		if _, ok := r.openSince("c1"); ok {
			t.Error("没有来取过")
		}
		first := time.Now()
		for range 5 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			r.take(ctx, "c1")
			cancel()
			time.Sleep(stationGoneAfter) // 交给采集器要一会儿
		}
		if since, ok := r.openSince("c1"); !ok || !since.Equal(first) {
			t.Errorf("一直在取：%v %v，要从 %v 起", since, ok, first)
		}
		time.Sleep(time.Second)
		if _, ok := r.openSince("c1"); ok {
			t.Error("不来取了还当成在取")
		}
		time.Sleep(time.Hour)
		again := time.Now()
		go r.take(t.Context(), "c1")
		time.Sleep(10 * time.Minute) // 一直挂着没有数据，也是在取
		if since, ok := r.openSince("c1"); !ok || !since.Equal(again) {
			t.Errorf("断了再来：%v %v，要从 %v 起", since, ok, again)
		}
	})
}
