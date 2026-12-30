//go:build linux

package outside

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/common/norace"
	"AtlHyper/model_v3/machine"
)

// fakeDocker 假的 Docker：一个在跑的容器 web-1，它的日志写成文件
type fakeDocker struct {
	socket, root string
	server       *http.Server
	connected    atomic.Int64
}

func (d *fakeDocker) start(t *testing.T) {
	t.Helper()
	const inspect = `{"Id":"abc123","Name":"/web-1","Created":"2026-01-01T00:00:00Z","RestartCount":2,"Image":"sha256:1","State":{"Status":"running","Running":true,"StartedAt":"2026-01-01T00:00:00Z"},"HostConfig":{},"Config":{"Hostname":"web","Image":"shop:1","Labels":{"com.docker.compose.project":"shop"},"Env":[]}}`
	answers := map[string]string{
		"/_ping":                  "OK",
		"/info":                   fmt.Sprintf(`{"DockerRootDir":%q,"LoggingDriver":"json-file"}`, d.root),
		"/containers/json":        `[{"Id":"abc123","Names":["/web-1"],"Image":"shop:1","State":"running","Labels":{}}]`,
		"/containers/abc123/json": inspect,
		"/containers/abc123/stats": `{"id":"abc123","name":"/web-1","read":"2026-01-01T00:00:10Z","preread":"2026-01-01T00:00:09Z","cpu_stats":{"cpu_usage":{"total_usage":2000000},"system_cpu_usage":4000000,"online_cpus":2},` +
			`"precpu_stats":{"cpu_usage":{"total_usage":1000000},"system_cpu_usage":2000000,"online_cpus":2},"memory_stats":{"usage":5000000,"limit":100000000,"stats":{"inactive_file":1000000}}}`,
	}
	d.server = &http.Server{ConnState: func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			d.connected.Add(1)
		}
	}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, "/v1.") {
			path = path[strings.Index(path[1:], "/")+1:]
		}
		w.Header().Set("Api-Version", "1.47")
		w.Header().Set("Content-Type", "application/json")
		if path == "/events" {
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		answer, ok := answers[path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(answer))
	})}
	listener, err := net.Listen("unix", d.socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = d.server.Serve(listener) }()
	t.Cleanup(func() { _ = d.server.Close() })
}

// Docker 没有在跑、起来、停了、又起来：容器跟着有、跟着没有，机器自己的指标一秒一份，一直没有断
func TestRun_DockerComesAndGoes(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Docker: true})
	s := testSettings(t, m)
	s.Granted = []string{grantDocker}
	docker := &fakeDocker{socket: s.Docker, root: filepath.Join(s.StateRoot, "docker")}
	dir := filepath.Join(docker.root, "containers", "abc123")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(dir, "abc123-json.log")
	if err := os.WriteFile(logFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	start(t, s)
	m.reported(t, "docker=missing", "rerun=false")

	docker.start(t)
	m.reported(t, "docker=ok", "docker_logs=json-file")
	eventually(t, 30*time.Second, func() error {
		for _, name := range []string{"container.cpu.utilization", "container.memory.usage.total", "container.restarts", "container.uptime", "file.count"} {
			if len(m.got(name)) == 0 {
				return fmt.Errorf("没有 %s", name)
			}
		}
		return nil
	})
	appendTo(t, logFile, `{"log":"容器说的\n","stream":"stdout","time":"2026-01-01T00:00:00Z"}`+"\n")
	eventually(t, 20*time.Second, func() error { return m.hasLogs("容器说的\n") })

	_ = docker.server.Close()
	_ = os.Remove(docker.socket)
	m.reported(t, "docker=missing")
	appendTo(t, logFile, `{"log":"停着的时候\n","stream":"stdout","time":"2026-01-01T00:00:01Z"}`+"\n")
	docker.start(t)
	m.reported(t, "docker=ok")
	eventually(t, 30*time.Second, func() error { return m.hasLogs("容器说的\n", "停着的时候\n") })
	m.noGaps(t, 3*time.Second)
}

// noGaps 机器自己的指标到现在为止没有断过：相邻两份最多隔这么久。带着竞态检测时慢几倍，放宽到四倍
func (m *fakeMaster) noGaps(t *testing.T, most time.Duration) {
	t.Helper()
	if norace.Enabled {
		most *= 4
	}
	times := m.got("node_load1")
	if len(times) < 5 {
		t.Fatalf("只有 %d 份", len(times))
	}
	for i := 1; i < len(times); i++ {
		if gap := times[i].Sub(times[i-1]); gap > most || gap <= 0 {
			t.Errorf("第 %d 份与前一份隔了 %s", i, gap)
		}
	}
	if gap := time.Since(times[len(times)-1]); gap > most+time.Second {
		t.Errorf("最后一份是 %s 之前的", gap)
	}
	t.Logf("%d 份，没有断", len(times))
}

// 套接字开着、Docker 停着时一次都不连：连上去会把它叫起来
func TestDockerGate_DoesNotWakeDocker(t *testing.T) {
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff})
	s := testSettings(t, m)
	docker := &fakeDocker{socket: s.Docker, root: s.StateRoot}
	if err := os.MkdirAll(filepath.Join(docker.root, "containers"), 0o755); err != nil {
		t.Fatal(err)
	}
	docker.start(t)
	gate := newDockerGate(s.Docker, filepath.Join(s.inState(machineconfig.DockerStateDir), "docker.sock"))
	var asleep atomic.Bool
	gate.asleep = func(ctx context.Context) bool { return asleep.Load() }
	if err := gate.serve(t.Context()); err != nil {
		t.Fatal(err)
	}
	through := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", gate.own)
	}}}
	ping := func() error {
		resp, err := through.Get("http://docker/_ping")
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	if state, info := gate.look(t.Context()); state != machine.ReadOK || info.Root != docker.root || info.LogsDriver != "json-file" {
		t.Fatalf("在跑的：%s %+v", state, info)
	}
	if err := ping(); err != nil {
		t.Fatalf("采集器从我们的套接字问：%v", err)
	}
	asleep.Store(true)
	gate.client.CloseIdleConnections()
	before := docker.connected.Load()
	if state, _ := gate.look(t.Context()); state != machine.ReadMissing {
		t.Errorf("停着的：%s", state)
	}
	if err := ping(); err == nil {
		t.Error("停着的还问得到")
	}
	if after := docker.connected.Load(); after != before {
		t.Errorf("停着的时候连了 %d 次", after-before)
	}
	if info, err := os.Stat(gate.own); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("我们的套接字别人也连得到：%v %v", info.Mode(), err)
	}
}

// 没有权限用 Docker 的套接字
func TestDockerGate_Denied(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 什么都读得了")
	}
	m := newFakeMaster(t, machine.Plan{})
	s := testSettings(t, m)
	docker := &fakeDocker{socket: s.Docker, root: s.StateRoot}
	docker.start(t)
	if err := os.Chmod(s.Docker, 0); err != nil {
		t.Fatal(err)
	}
	gate := newDockerGate(s.Docker, "")
	gate.asleep = func(context.Context) bool { return false }
	if state, _ := gate.look(t.Context()); state != machine.ReadDenied {
		t.Errorf("没有权限：%s", state)
	}
}
