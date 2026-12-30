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

// 应用送来的再多，机器自己的指标与日志照样收得下，也先被取走；一台机器的应用占不满别的机器的
func TestRelay_AppsComeLast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay(time.Now)
		for _, c := range []string{"c1", "c2"} {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			r.take(ctx, c)
			cancel()
		}
		reserve := func(cluster, machine, signal string, size int64) error {
			_, err := r.reserve(cluster, machine, signal, size)
			return err
		}
		if err := reserve("c1", "busy", agentproto.SignalAppTraces, maxAppBatchBytes); err != nil {
			t.Fatal(err)
		}
		if err := reserve("c1", "busy", agentproto.SignalAppTraces, 1); !errors.Is(err, errTooMuchHeld) {
			t.Errorf("一台机器的链路占过了它的那一份：%v", err)
		}
		if err := reserve("c1", "other", agentproto.SignalAppTraces, maxAppBatchBytes); err != nil {
			t.Errorf("别的机器的链路收不下了：%v", err)
		}
		machines := 0
		for ; reserve("c1", fmt.Sprint("m", machines), agentproto.SignalAppTraces, maxAppBatchBytes) == nil; machines++ {
			if machines > 100 {
				t.Fatal("应用的没有上限")
			}
		}
		if got := r.clusters["c1"].held.of(agentproto.RankApps); got != maxHeldPerCluster/4 {
			t.Errorf("应用的占到了 %d，要停在一个集群的四分之一", got)
		}
		for i := range maxHeldPerCluster / 4 / maxHeldPerMachine {
			if err := reserve("c1", fmt.Sprint("l", i), agentproto.SignalLogs, maxHeldPerMachine); err != nil {
				t.Errorf("机器的日志收不下了：%v", err)
			}
		}
		if err := reserve("c1", "l9", agentproto.SignalLogs, 1); !errors.Is(err, errTooMuchHeld) {
			t.Errorf("日志与应用的合起来占过了一半：%v", err)
		}
		for i := range maxHeldPerCluster / 2 / maxHeldPerMachine {
			if err := reserve("c1", fmt.Sprint("p", i), agentproto.SignalMetrics, maxHeldPerMachine); err != nil {
				t.Errorf("机器的指标收不下了：%v", err)
			}
		}

		for i, signal := range []string{agentproto.SignalAppTraces, agentproto.SignalLogs, agentproto.SignalAppMetrics, agentproto.SignalMetrics, agentproto.SignalAppLogs, agentproto.SignalLogs} {
			b := batchOf(fmt.Sprintf("b%d", i), "m1", 10)
			b.Signal = signal
			sending(t.Context(), r, "c2", b)
		}
		if got := ids(r.take(t.Context(), "c2")); got != "[b3 b1 b5 b0 b2 b4]" {
			t.Errorf("取到 %s", got)
		}
		time.Sleep(time.Minute)
	})
}

// 应用的一批只能小一些：比一台机器占得到的还大，会一直收不下、一直重送
func TestBatchLimit(t *testing.T) {
	for signal, want := range map[string]int64{agentproto.SignalMetrics: maxBatchBytes, agentproto.SignalLogs: maxBatchBytes,
		agentproto.SignalAppTraces: maxAppBatchBytes, agentproto.SignalAppMetrics: maxAppBatchBytes, agentproto.SignalAppLogs: maxAppBatchBytes} {
		if got := batchLimit(signal); got != want || got > heldPerMachine(signal) {
			t.Errorf("%s：一批最大 %d，要 %d，不能超过一台占得到的 %d", signal, got, want, heldPerMachine(signal))
		}
	}
}
