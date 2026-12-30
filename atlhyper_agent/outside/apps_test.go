package outside

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

func freePort(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}

// 开在哪一对：先用原来的；两个里有一个让人占了就两个一起换；都有人占说不行；记在盘上的读得回来
func TestChoosePorts(t *testing.T) {
	before := standardPorts
	t.Cleanup(func() { standardPorts = before })
	var held []net.Listener
	var pairs []ports
	for range 3 {
		a, http := freePort(t)
		b, grpc := freePort(t)
		held, pairs = append(held, a, b), append(pairs, ports{http, grpc})
	}
	standardPorts = pairs[1:]
	if _, ok := choosePorts(pairs[0]); ok {
		t.Error("都有人占还说行")
	}
	_ = held[4].Close()
	if _, ok := choosePorts(pairs[0]); ok {
		t.Error("只空出一个还说行")
	}
	_ = held[5].Close()
	if got, ok := choosePorts(ports{}, pairs[0]); !ok || got != pairs[2] {
		t.Errorf("空出来的那一对 %+v %v", got, ok)
	}
	_, _ = held[0].Close(), held[1].Close()
	if got, ok := choosePorts(ports{}, pairs[0]); !ok || got != pairs[0] {
		t.Errorf("原来的空着就用原来的 %+v %v", got, ok)
	}
	file := filepath.Join(t.TempDir(), "ports")
	if got := readPorts(file); got != (ports{}) {
		t.Errorf("没有记过 %+v", got)
	}
	if err := keepPorts(file, pairs[0]); err != nil || readPorts(file) != pairs[0] {
		t.Errorf("记下来的 %+v %v", readPorts(file), err)
	}
}

// 应用两种协议、最大的那种一直不停地送：机器自己的指标一秒一份没有断，内存没有过线；送不进来的都说晚点再送
func TestApps_FloodDoesNotTouchTheMachine(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Apps: true})
	s := testSettings(t, m)
	l1, http1 := freePort(t)
	l2, grpc1 := freePort(t)
	_, _ = l1.Close(), l2.Close()
	program := filepath.Join(t.TempDir(), "atlhyper-agent")
	if out, err := exec.Command("go", "build", "-tags", "remove_all_sd", "-o", program, "AtlHyper/cmd/atlhyper_agent").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	agent := exec.Command(program, "machine") // 单独一个进程：量得出它自己用了多少内存
	agent.Env = append(os.Environ(), "ATLHYPER_TO="+m.URL, "ATLHYPER_TOKEN="+testToken, "ATLHYPER_STATE_ROOT="+s.StateRoot, "ATLHYPER_RUNTIME_DIR="+s.RuntimeDir, "ATLHYPER_RUNS="+s.Runs,
		"ATLHYPER_METRICS_EVERY=1s", fmt.Sprintf("APPS_HTTP_PORT=%d", http1), fmt.Sprintf("APPS_GRPC_PORT=%d", grpc1), fmt.Sprintf("GOMEMLIMIT=%dMiB", machineconfig.GoMemoryMiB), "GOMAXPROCS=2")
	var said bytes.Buffer
	agent.Stderr = &said
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- agent.Wait() }()
	t.Cleanup(func() { _ = agent.Process.Kill() })
	m.reported(t, "apps=ok", fmt.Sprintf("apps_http=%d", http1))

	td := ptrace.NewTraces()
	spans := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans()
	for range 16_000 {
		span := spans.AppendEmpty()
		span.SetName("GET /orders")
		span.SetTraceID([16]byte{1})
		span.SetSpanID([8]byte{1})
		for i := range 6 {
			span.Attributes().PutStr(fmt.Sprintf("http.request.attribute.%d", i), strings.Repeat("v", 25))
		}
	}
	request := ptraceotlp.NewExportRequestFromTraces(td)
	raw, err := request.MarshalProto()
	if err != nil {
		t.Fatal(err)
	}
	var taken, later, refused atomic.Int64
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var senders sync.WaitGroup
	for i := range 24 {
		senders.Go(func() {
			conn, err := grpc.NewClient(fmt.Sprintf("127.0.0.1:%d", grpc1), grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			client := ptraceotlp.NewGRPCClient(conn)
			for ctx.Err() == nil {
				if i%2 == 0 {
					if _, err := client.Export(ctx, request); err == nil {
						taken.Add(1)
					} else {
						later.Add(1)
						time.Sleep(50 * time.Millisecond)
					}
					continue
				}
				resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/traces", http1), "application/x-protobuf", bytes.NewReader(raw))
				if err != nil {
					continue
				}
				_ = resp.Body.Close()
				switch resp.StatusCode {
				case http.StatusOK:
					taken.Add(1)
				case http.StatusServiceUnavailable, http.StatusTooManyRequests:
					later.Add(1)
				default:
					refused.Add(1)
				}
			}
		})
	}
	most := 0
	for ctx.Err() == nil {
		most = max(most, anonymousMiB(t, agent.Process.Pid))
		time.Sleep(200 * time.Millisecond)
	}
	senders.Wait()
	t.Logf("一次 %d KB，收下 %d 次，让晚点再送 %d 次；内存最高 %d MiB", len(raw)>>10, taken.Load(), later.Load(), most)
	if taken.Load() == 0 || later.Load() == 0 || refused.Load() != 0 {
		t.Errorf("收下 %d、晚点再送 %d、不收 %d：没有真的打起来，或把数据丢了", taken.Load(), later.Load(), refused.Load())
	}
	if most > machineconfig.ServiceMemoryMiB-50 {
		t.Errorf("用到 %d MiB，整个服务的上限是 %d", most, machineconfig.ServiceMemoryMiB)
	}
	m.noGaps(t, 4*time.Second)
	if err := agent.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("退出时 %v\n%s", err, said.String())
		}
	case <-time.After(30 * time.Second):
		t.Error("30 秒没有停下来")
	}
}

// anonymousMiB 一个进程用了多少内存，不算文件缓存
func anonymousMiB(t *testing.T, pid int) int {
	t.Helper()
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(status)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "RssAnon:" {
			kb, _ := strconv.Atoi(fields[1])
			return kb >> 10
		}
	}
	return 0
}
