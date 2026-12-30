//go:build realstore

package storetest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/memorytables"
	"AtlHyper/atlhyper_agent_v2/sdk"
)

// arrangeMemory 等采集器把表都建好，在前面放上内存表
func arrangeMemory(t testing.TB, store sdk.ClickHouseStore) *memorytables.Keeper {
	t.Helper()
	keeper := memorytables.NewKeeper(store, time.Minute)
	waitFor(t, "内存表没有搭好", time.Minute, func() bool {
		if err := keeper.Arrange(context.Background()); err != nil {
			t.Logf("搭内存表：%v", err)
			return false
		}
		return number(t, store, `SELECT count() FROM system.tables WHERE database = currentDatabase() AND engine = 'Buffer'`) == 9
	})
	return keeper
}

func number(t testing.TB, store sdk.ClickHouseClient, query string) int64 {
	t.Helper()
	var n int64
	if err := store.QueryRow(context.Background(), "SELECT toInt64(("+query+"))").Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
	return n
}

// sendBatch 送 n 段名叫 name 的链路，每段各一条
func sendBatch(t testing.TB, name string, n int) {
	t.Helper()
	var spans []span
	at := time.Now()
	for i := range n {
		spans = append(spans, span{trace: fmt.Sprintf("%016x%016x", at.UnixNano(), i+1), id: fmt.Sprintf("%016x", at.UnixNano()+int64(i)), name: name, kind: 2, start: at, took: time.Millisecond})
	}
	send(t, "traces", object{"resourceSpans": []object{spansOf("memory", spans...)}})
}

func batchOf(name string) string {
	return "SELECT count() FROM otel_traces WHERE SpanName = '" + name + "'"
}

func docker(t testing.TB, args ...string) {
	t.Helper()
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker %v: %v\n%s", args, err, out)
	}
}

const (
	clickhouseContainer = "atlhyper-storetest-clickhouse"
	stationContainer    = "atlhyper-storetest-station-collector"
)

func TestMemoryTables(t *testing.T) {
	store := startStack(t, serveFakes(t, newFakes()))
	ctx := context.Background()
	arrives := func(name string, n int64) {
		t.Helper()
		waitFor(t, fmt.Sprintf("%s 没有到齐（要 %d）", name, n), time.Minute, func() bool { return number(t, store, batchOf(name)) >= n })
	}
	onDisk := func(name string) int64 {
		return number(t, store, "SELECT count() FROM otel_traces_store WHERE SpanName = '"+name+"'")
	}
	ready := func() {
		t.Helper()
		waitFor(t, "ClickHouse 没有再起来", 90*time.Second, answers("http://127.0.0.1:8123/ping"))
	}

	// 以前直接写在盘上的，搭好之后照样在
	sendBatch(t, "before", 50)
	arrives("before", 50)
	keeper := arrangeMemory(t, store)
	if got := number(t, store, batchOf("before")); got != 50 || onDisk("before") != 50 {
		t.Fatalf("搭内存表之后以前的剩 %d，盘上 %d", got, onDisk("before"))
	}

	t.Run("采集器写得进内存，马上查得到，按编号也找得到", func(t *testing.T) {
		sendBatch(t, "held", 100)
		arrives("held", 100)
		if n := onDisk("held"); n != 0 {
			t.Errorf("还没到点，盘上已经有 %d", n)
		}
		if n := number(t, store, memorytables.HeldRowsQuery); n < 100 {
			t.Errorf("数出来内存里只有 %d 行", n)
		}
		if n := number(t, store, `SELECT count() FROM otel_traces_trace_id_ts WHERE TraceId IN (SELECT TraceId FROM otel_traces WHERE SpanName = 'held')`); n != 100 {
			t.Errorf("按编号找得到 %d 条，要 100", n)
		}
		if err := keeper.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		if n, all := onDisk("held"), number(t, store, batchOf("held")); n != 100 || all != 100 {
			t.Errorf("落盘之后盘上 %d、一共 %d", n, all)
		}
	})

	t.Run("采集器重启后照旧写进内存", func(t *testing.T) {
		docker(t, "restart", "-t", "20", stationContainer)
		waitFor(t, "采集器没有再起来", 90*time.Second, answers("http://127.0.0.1:13133/"))
		sendBatch(t, "after restart", 30)
		arrives("after restart", 30)
		if n := onDisk("after restart"); n != 0 {
			t.Errorf("写到盘上了：%d", n)
		}
	})

	// 查询先定下读盘上哪些块、再去读内存：中间落了盘就两边都读不到
	t.Run("落盘时正在查的不会少读", func(t *testing.T) {
		if shrunk := countWhileFlushing(t, store, func() error { return store.Exec(ctx, "OPTIMIZE TABLE otel_logs") }); shrunk == 0 {
			t.Log("⚠️ 对照：不错开时这一次也没有碰上，下面的通过说明不了什么")
		} else {
			t.Logf("对照：不错开时有 %d 次读少了", shrunk)
		}
		if shrunk := countWhileFlushing(t, store, func() error { return keeper.Flush(ctx) }); shrunk != 0 {
			t.Errorf("错开之后仍有 %d 次读少了", shrunk)
		}
	})

	stopAndStart := func() {
		t.Helper()
		docker(t, "stop", "-t", "60", clickhouseContainer)
		docker(t, "start", clickhouseContainer)
		ready()
	}
	// 照 K8s 停 Pod 的先后：ClickHouse 的停前钩子与采集器的停同时开始，两样都完了 ClickHouse 才停
	t.Run("正常关停不丢", func(t *testing.T) {
		script, err := os.ReadFile("../../../../deploy/helm/atlhyper/files/clickhouse-before-stop.sh")
		if err != nil {
			t.Fatal(err)
		}
		sendBatch(t, "stopped", 80)
		arrives("stopped", 80)
		if n := onDisk("stopped"); n != 0 {
			t.Fatalf("已经在盘上了：%d", n)
		}
		sendBatch(t, "stopping", 60) // 采集器说收下了，还没有写进库
		began := time.Now()
		var hook sync.WaitGroup
		hook.Go(func() {
			if out, err := exec.Command("docker", "exec", clickhouseContainer, "bash", "-c", string(script)).CombinedOutput(); err != nil {
				t.Errorf("停前钩子：%v\n%s", err, out)
			}
		})
		docker(t, "stop", "-t", "60", stationContainer)
		hook.Wait()
		if took := time.Since(began); took > 30*time.Second {
			t.Errorf("用了 %s：没有认出采集器已经退了", took.Round(time.Second))
		}
		stopAndStart()
		docker(t, "start", stationContainer)
		waitFor(t, "采集器没有再起来", 90*time.Second, answers("http://127.0.0.1:13133/"))
		for name, want := range map[string]int64{"stopped": 80, "stopping": 60} {
			if n := number(t, store, batchOf(name)); n != want {
				t.Errorf("%s 剩 %d，要 %d", name, n, want)
			}
		}
	})

	// 只是 ClickHouse 自己重启：它落不落、哪个版本落，记下来，不作要求
	t.Run("ClickHouse 自己重启时落不落", func(t *testing.T) {
		sendBatch(t, "restarted", 80)
		arrives("restarted", 80)
		stopAndStart()
		n := number(t, store, batchOf("restarted"))
		t.Logf("内存里的 80 条剩 %d", n)
		if n < 80 {
			out, _ := exec.Command("docker", "exec", clickhouseContainer, "sh", "-c", `grep -hiE "buffer|shut|<Error>|<Fatal>" /var/log/clickhouse-server/clickhouse-server.log | tail -n 40`).CombinedOutput()
			t.Logf("它的日志：\n%s", out)
		}
	})

	t.Run("强行结束只丢内存里的，之后照常", func(t *testing.T) {
		sendBatch(t, "killed", 60)
		arrives("killed", 60)
		docker(t, "kill", "-s", "KILL", clickhouseContainer)
		sendBatch(t, "while down", 40) // 库不在的时候送的，采集器攒着重送
		time.Sleep(5 * time.Second)
		docker(t, "start", clickhouseContainer)
		ready()
		t.Logf("内存里的 60 条剩 %d", number(t, store, batchOf("killed")))
		if n := number(t, store, batchOf("stopped")); n != 80 {
			t.Errorf("以前落了盘的剩 %d，要 80", n)
		}
		arrives("while down", 40)
		sendBatch(t, "back", 20)
		arrives("back", 20)
		if n := number(t, store, batchOf("while down")); n != 40 {
			t.Errorf("库不在时送的有 %d，要 40", n)
		}
	})

	// 库卡住不回话：采集器等到超时就重送，头一次的可能也写进去了
	t.Run("卡住之后重送", func(t *testing.T) {
		docker(t, "pause", clickhouseContainer)
		sendBatch(t, "stalled", 70)
		time.Sleep(35 * time.Second)
		docker(t, "unpause", clickhouseContainer)
		arrives("stalled", 70)
		time.Sleep(40 * time.Second)
		if n := number(t, store, batchOf("stalled")); n != 70 {
			t.Errorf("送了 70，存了 %d", n)
		}
	})

	t.Run("拆掉之后和原来一样", func(t *testing.T) {
		sendBatch(t, "last held", 25)
		arrives("last held", 25)
		total := number(t, store, "SELECT count() FROM otel_traces")
		if err := memorytables.NewKeeper(store, 0).Arrange(ctx); err != nil {
			t.Fatal(err)
		}
		if n := number(t, store, `SELECT count() FROM system.tables WHERE database = currentDatabase() AND (engine = 'Buffer' OR endsWith(name, '_store'))`); n != 0 {
			t.Errorf("还剩 %d 张", n)
		}
		if n := number(t, store, "SELECT count() FROM otel_traces"); n != total {
			t.Errorf("拆之前 %d，之后 %d", total, n)
		}
		sendBatch(t, "direct", 15)
		arrives("direct", 15)
		if n := number(t, store, `SELECT count() FROM otel_traces_trace_id_ts WHERE TraceId IN (SELECT TraceId FROM otel_traces WHERE SpanName = 'direct')`); n != 15 {
			t.Errorf("拆掉之后按编号找得到 %d 条，要 15", n)
		}
	})
}

// countWhileFlushing 一边写一边落盘一边数，数出来的只该变多；回答变少了几次
func countWhileFlushing(t *testing.T, store sdk.ClickHouseStore, flush func() error) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var shrunk atomic.Int64
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for last := int64(0); ctx.Err() == nil; {
				var n int64
				if err := store.QueryRow(context.Background(), "SELECT toInt64(count()) FROM otel_logs WHERE Body = 'counted'").Scan(&n); err != nil {
					t.Errorf("数：%v", err)
					return
				}
				if n < last {
					shrunk.Add(1)
				}
				last = max(last, n)
			}
		})
	}
	for ctx.Err() == nil {
		if err := store.Exec(context.Background(), "INSERT INTO otel_logs (Timestamp, Body) SELECT now64(9), 'counted' FROM numbers(200)"); err != nil {
			t.Errorf("写：%v", err)
			break
		}
		if err := flush(); err != nil {
			t.Errorf("落盘：%v", err)
			break
		}
	}
	cancel()
	wg.Wait()
	return shrunk.Load()
}
