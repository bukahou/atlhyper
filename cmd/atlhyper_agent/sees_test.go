//go:build linux

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"

	"AtlHyper/model_v3/machine"
)

const asProgram = "ATLHYPER_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgram) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// receiver 假的 Station、假的主控：记下送来了哪些
type receiver struct {
	*httptest.Server
	mu      sync.Mutex
	plan    machine.Plan
	metrics map[string]bool
	logs    []string
	report  string
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{metrics: map[string]bool{}}
	r.Server = httptest.NewServer(r)
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	if zipped, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
		body, _ = io.ReadAll(zipped)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case req.URL.Path == machine.PlanPath:
		_, _ = io.WriteString(w, r.plan.Encode())
	case req.URL.Path == machine.ReportPath:
		r.report = string(body)
	case strings.HasSuffix(req.URL.Path, "/v1/metrics"):
		request := pmetricotlp.NewExportRequest()
		_ = request.UnmarshalProto(body)
		for _, resource := range request.Metrics().ResourceMetrics().All() {
			for _, scope := range resource.ScopeMetrics().All() {
				for _, metric := range scope.Metrics().All() {
					r.metrics[metric.Name()] = true
				}
			}
		}
	case strings.HasSuffix(req.URL.Path, "/v1/logs"):
		request := plogotlp.NewExportRequest()
		_ = request.UnmarshalProto(body)
		for _, resource := range request.Logs().ResourceLogs().All() {
			for _, scope := range resource.ScopeLogs().All() {
				for _, record := range scope.LogRecords().All() {
					r.logs = append(r.logs, record.Body().AsString())
				}
			}
		}
	}
}

func (r *receiver) has(check func() bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return check()
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}

func program(ctx context.Context, environ []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Env = append([]string{asProgram + "=1", "PATH=" + os.Getenv("PATH")}, environ...)
	return cmd
}

// kept 跑起来，等 enough 为真再停；返回它说的话
func kept(t *testing.T, cmd *exec.Cmd, enough func() bool) string {
	t.Helper()
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(50 * time.Second); !enough() && time.Now().Before(deadline); {
		time.Sleep(200 * time.Millisecond)
	}
	ok := enough()
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil || !ok {
		t.Fatalf("没有等到要的，或没有好好停下：%v\n%s", err, said.String())
	}
	return said.String()
}

// withoutIt 当成已经关好了叫它跑，它一试就知道没有关上，照旧跑：对照用
const withoutIt = `ATLHYPER_SIGHT={}`

const closedSaid = "只看得到该看的目录，别处的文件读不到"

// sameAsWithout 开着这一层，收到的指标一种都不少
func sameAsWithout(t *testing.T, with, without *receiver) {
	t.Helper()
	if len(without.metrics) < 40 {
		t.Fatalf("对照的那一次只收到 %d 种指标", len(without.metrics))
	}
	for _, name := range slices.Sorted(maps.Keys(without.metrics)) {
		if !with.metrics[name] {
			t.Errorf("开着这一层时少了 %s", name)
		}
	}
}

func hasLandlock(t *testing.T) {
	lsm, _ := os.ReadFile("/sys/kernel/security/lsm")
	if !strings.Contains(string(lsm), "landlock") {
		t.Skipf("这台的内核没有打开 Landlock（%s），试不了真的关上", lsm)
	}
}

func TestNode_SeesAllItCollectsAndNothingElse(t *testing.T) {
	hasLandlock(t)
	run := func(extra ...string) (*receiver, string, []string) {
		station := newReceiver(t)
		environ := append([]string{"NODE_NAME=node-1", "POD_NAME=agent-x7k2p", "POD_NAMESPACE=observability", "POD_UID=00000000-0000-0000-0000-000000000001", "NODE_IP=127.0.0.1",
			"AGENT_NODE_PROC=/proc", "AGENT_NODE_SYS=/sys", "AGENT_NODE_ROOT=/", "AGENT_NODE_EXPORTER_CONTAINER=agent", "AGENT_STATION_URL=" + station.URL, "AGENT_BUFFER=1m",
			"AGENT_APPS_GRPC_PORT=" + freePort(t), "AGENT_APPS_HTTP_PORT=" + freePort(t), "AGENT_COLLECTOR_MEMORY_LIMIT_MIB=500", "AGENT_COLLECTOR_MEMORY_SPIKE_MIB=100",
			"AGENT_COLLECTOR_HEALTH_ADDRESS=127.0.0.1:" + freePort(t), "AGENT_COLLECTOR_METRICS_ADDRESS=127.0.0.1:" + freePort(t)}, extra...)
		said := kept(t, program(t.Context(), environ), func() bool { return station.has(func() bool { return station.metrics["node_load1"] }) })
		return station, said, environ
	}
	with, said, environ := run()
	if !strings.Contains(said, closedSaid) {
		t.Errorf("没有关上：%s", said)
	}
	without, _, _ := run(withoutIt)
	sameAsWithout(t, with, without)

	out, err := program(t.Context(), environ, "can-read", "/proc/stat", "/etc/passwd", "/").Output()
	if text := string(out); err != nil || !strings.Contains(text, "yes /proc/stat\n") || !strings.Contains(text, "no /etc/passwd: ") || !strings.Contains(text, "no /: ") {
		t.Errorf("can-read：%v\n%s", err, out)
	}
}

func TestMachine_SeesAllItCollectsAndNothingElse(t *testing.T) {
	hasLandlock(t)
	run := func(extra ...string) (*receiver, string) {
		dir, logs := t.TempDir(), t.TempDir()
		at := func(name string) string { return filepath.Join(dir, name) }
		file := filepath.Join(logs, "app.log")
		write := func(path, text string) {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"atlhyper-machine", "atlhyper-machine-docker", "atlhyper-machine-apps", "run", "programs", "runs/alice"} {
			if err := os.MkdirAll(at(name), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		write(at("files"), fmt.Sprintf("file=%s\nreal=%s\n", file, file))
		write(file, "before\n")
		master := newReceiver(t)
		master.plan = machine.Plan{Revision: "r1", Logs: machine.LogsAll, Apps: true, Files: []string{file}}
		environ := append([]string{"ATLHYPER_TO=" + master.URL, "ATLHYPER_TOKEN=atlm_test", "ATLHYPER_NAMED_FILES=" + at("files"), "ATLHYPER_STATE_ROOT=" + dir, "ATLHYPER_RUNS=" + at("runs/*"),
			"ATLHYPER_RUNTIME_DIR=" + at("run"), "ATLHYPER_PROGRAMS=" + at("programs"), "ATLHYPER_DOCKER_SOCKET=" + at("none.sock"), "ATLHYPER_METRICS_EVERY=1s"}, extra...)
		step := 0
		said := kept(t, program(t.Context(), environ, "machine"), func() bool {
			got := func(line string) bool { return master.has(func() bool { return slices.Contains(master.logs, line) }) }
			switch {
			case step == 0 && master.has(func() bool { return strings.Contains(master.report, "file=ok") && master.metrics["node_load1"] }):
				if err := os.Rename(file, file+".1"); err != nil { // 日志轮转
					t.Error(err)
				}
				write(file, "after rotation\n")
				step++
			case step == 1:
				return got("after rotation")
			}
			return false
		})
		return master, said
	}
	with, said := run()
	if !strings.Contains(said, closedSaid) {
		t.Errorf("没有关上：%s", said)
	}
	without, _ := run(withoutIt)
	sameAsWithout(t, with, without)
	program := func(report string) string { return strings.SplitN(report, "apps_http=", 2)[0] } // 后面是随手挑的端口、临时目录
	if program(with.report) != program(without.report) {
		t.Errorf("报给主控的不一样：\n%s\n%s", with.report, without.report)
	}
}
