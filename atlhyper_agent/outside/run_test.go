package outside

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/sight"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// runs 读机器的库一个进程只能设一次：这个包里的测试都用同一个目录
var runs string

func TestMain(m *testing.M) {
	runs, _ = os.MkdirTemp("", "atlhyper-runs")
	debug.SetMemoryLimit(machineconfig.GoMemoryMiB << 20) // 与装起来时一样（GOMEMLIMIT）：不设的话，前一条测试留下的迟迟不回收，内存上限那一道会先不收
	code := m.Run()
	_ = os.RemoveAll(runs)
	os.Exit(code)
}

const testToken = "atlm_test"

// fakeMaster 假的主控：说收什么，收下报告与数据
type fakeMaster struct {
	*httptest.Server
	mu      sync.Mutex
	plan    machine.Plan
	extra   string // 收什么后面另加的几行
	down    bool   // 收不了：什么都回 503
	report  string
	metrics map[string][]time.Time // 指标名 → 各次的时刻
	logs    []string
	paths   []string // 各条日志写着从哪个文件来
	spans   int

	files       map[string][]byte // 给机器下载的
	downloads   []string
	stationAway bool
}

func (m *fakeMaster) download(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, machine.ProgramsPath)
	m.downloads = append(m.downloads, name)
	if r.Header.Get("Authorization") != "" {
		http.Error(w, "下载不该带着令牌", http.StatusBadRequest)
		return
	}
	if content, ok := m.files[name]; ok {
		_, _ = w.Write(content)
		return
	}
	http.NotFound(w, r)
}

func newFakeMaster(t *testing.T, plan machine.Plan) *fakeMaster {
	t.Helper()
	m := &fakeMaster{plan: plan, metrics: map[string][]time.Time{}}
	m.Server = httptest.NewServer(m)
	t.Cleanup(m.Close)
	return m
}

func (m *fakeMaster) with(change func(*fakeMaster)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(m)
}

func (m *fakeMaster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		if zipped, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			body, _ = io.ReadAll(zipped)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, machine.ProgramsPath) {
		m.download(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		http.Error(w, "unknown token", http.StatusUnauthorized)
		return
	}
	if m.down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	switch r.URL.Path {
	case machine.PlanPath:
		_, _ = io.WriteString(w, m.plan.Encode()+m.extra)
	case machine.ReportPath:
		m.report = string(body)
	case machine.StatusPath:
		_, _ = fmt.Fprintf(w, "machine=test\nstation=%t\nmetrics=%d\n", !m.stationAway, len(m.metrics["node_load1"]))
	case "/ingest/v1/metrics":
		request := pmetricotlp.NewExportRequest()
		_ = request.UnmarshalProto(body)
		for _, resource := range request.Metrics().ResourceMetrics().All() {
			for _, group := range resource.ScopeMetrics().All() {
				for _, one := range group.Metrics().All() {
					at := time.Time{}
					if one.Type() == pmetric.MetricTypeSum {
						at = one.Sum().DataPoints().At(0).Timestamp().AsTime()
					} else {
						at = one.Gauge().DataPoints().At(0).Timestamp().AsTime()
					}
					m.metrics[one.Name()] = append(m.metrics[one.Name()], at)
				}
			}
		}
	case "/ingest/v1/logs":
		request := plogotlp.NewExportRequest()
		_ = request.UnmarshalProto(body)
		for _, resource := range request.Logs().ResourceLogs().All() {
			for _, group := range resource.ScopeLogs().All() {
				for _, one := range group.LogRecords().All() {
					m.logs = append(m.logs, one.Body().AsString())
					if path, ok := one.Attributes().Get("log.file.path"); ok {
						m.paths = append(m.paths, path.Str())
					}
				}
			}
		}
	case "/ingest/apps/v1/traces":
		request := ptraceotlp.NewExportRequest()
		_ = request.UnmarshalProto(body)
		m.spans += request.Traces().SpanCount()
	default:
		http.NotFound(w, r)
	}
}

func (m *fakeMaster) got(metric string) []time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.metrics[metric])
}

func testSettings(t *testing.T, m *fakeMaster) Settings {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "ao") // 套接字的路径最长 107 个字节，t.TempDir() 的太长
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	s := Settings{Master: m.URL, Token: testToken, GrantedFor: "r1", StateRoot: root, Runs: runs + "/*", RuntimeDir: filepath.Join(root, "run"),
		NamedFiles: filepath.Join(root, "files"), Docker: filepath.Join(root, "real.sock"), MetricsEvery: time.Second, Bridge: "203.0.113.1"}
	for _, dir := range []string{s.RuntimeDir, s.inState(machineconfig.StateDir), s.inState(machineconfig.DockerStateDir), s.inState(machineconfig.AppsStateDir)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// start 跑起来；回来的函数停下它并等它停好
func start(t *testing.T, s Settings) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, s, sight.View{}) }()
	stop = sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("停的时候：%v", err)
			}
		case <-time.After(40 * time.Second):
			t.Error("40 秒没有停下来")
		}
	})
	t.Cleanup(stop)
	return stop
}

func eventually(t *testing.T, within time.Duration, check func() error) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s 之内没有等到：%v", within, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (m *fakeMaster) reported(t *testing.T, lines ...string) {
	t.Helper()
	eventually(t, 40*time.Second, func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, line := range lines {
			if !strings.Contains("\n"+m.report, "\n"+line+"\n") {
				return fmt.Errorf("报告里没有 %q：\n%s", line, m.report)
			}
		}
		return nil
	})
}

// 照主控说的收，变了自己换；连不上主控时重新起来，照上一次说的收，存着，接上以后一条不少
func TestRun_FollowsTheMasterAndSurvivesWithoutIt(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff})
	s := testSettings(t, m)
	if err := os.MkdirAll(filepath.Join(runs, "root"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "root", "a.prom"), []byte("# TYPE atlhyper_script_run_exit_code gauge\natlhyper_script_run_exit_code{script=\"backup\",user=\"root\"} 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stop := start(t, s)
	names := []string{"node_load1", "node_os_info", "node_filesystem_avail_bytes", "node_memory_MemAvailable_bytes", metrics.MetricAgentMemory}
	if !thisSystem().ownOnly {
		names = append(names, "atlhyper_script_run_exit_code")
	}
	eventually(t, 30*time.Second, func() error {
		for _, name := range names {
			if len(m.got(name)) == 0 {
				return fmt.Errorf("没有 %s", name)
			}
		}
		return nil
	})
	m.reported(t, "revision=r1", "rerun=false", "logs=", "docker=", "arch="+runtime.GOARCH)
	if local, _ := os.ReadFile(filepath.Join(s.RuntimeDir, "report")); !strings.Contains(string(local), "revision=r1\n") {
		t.Errorf("本机那一份 %q", local)
	}

	// 多收一个文件、一个读不了的、一个还没有的
	file, secret := filepath.Join(t.TempDir(), "app.log"), filepath.Join(t.TempDir(), "secret.log")
	for name, mode := range map[string]os.FileMode{file: 0o644, secret: 0o000} {
		if err := os.WriteFile(name, []byte("以前的\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	m.with(func(m *fakeMaster) {
		m.plan = machine.Plan{Revision: "r2", Logs: machine.LogsOff, Files: []string{file, secret, "/nonexistent/*.log"}}
	})
	stop()
	allow(t, s, file, secret, "/nonexistent/*.log") // 在这台机器上又跑了一次命令
	stop = start(t, s)                              // 起来就问，不等一分钟
	m.reported(t, "revision=r2", "rerun=true", "file=ok "+file, "file=denied "+secret, "file=missing /nonexistent/*.log")
	time.Sleep(3 * time.Second) // 采集器一秒看一次文件：头一次看到之前写的不算
	appendTo(t, file, "第一行\n")
	eventually(t, 20*time.Second, func() error { return m.hasLogs("第一行") })

	// 主控收不了，机器又重启了一次：照上一次说的收，存在盘上
	m.with(func(m *fakeMaster) { m.down = true })
	stop()
	appendTo(t, file, "停着的时候写的\n")
	began := time.Now()
	stop = start(t, s)
	time.Sleep(5 * time.Second)
	appendTo(t, file, "连不上的时候写的\n")
	time.Sleep(2 * time.Second)
	m.with(func(m *fakeMaster) { m.down = false })
	eventually(t, 60*time.Second, func() error { return m.hasLogs("第一行", "停着的时候写的", "连不上的时候写的") })
	eventually(t, 60*time.Second, func() error {
		n := 0
		for _, at := range m.got("node_load1") {
			if at.After(began) && at.Before(began.Add(6*time.Second)) {
				n++
			}
		}
		if n < 3 {
			return fmt.Errorf("连不上的那 6 秒里只有 %d 份", n)
		}
		return nil
	})
	times := m.got("node_load1")
	slices.SortFunc(times, time.Time.Compare)
	if len(slices.CompactFunc(slices.Clone(times), time.Time.Equal)) != len(times) {
		t.Error("同一份送了两遍")
	}
}

// hasLogs 到了的正好是这几条，一条不多
func (m *fakeMaster) hasLogs(want ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := slices.Sorted(slices.Values(m.logs)); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		return fmt.Errorf("到了的日志 %q，要 %q", got, want)
	}
	return nil
}

func appendTo(t *testing.T, file, text string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}
