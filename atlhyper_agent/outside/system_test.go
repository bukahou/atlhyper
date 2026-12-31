package outside

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/sight"
	"AtlHyper/model_v3/machine"
)

// ownOnlySystem 在 Mac 上就是这台，在别处照着它的样子
func ownOnlySystem() system {
	if on := thisSystem(); on.ownOnly {
		return on
	}
	return system{name: machine.SystemMac, model: "Mac mini (Mac16,10), Apple M4", ownOnly: true}
}

// 主控什么都要，这种系统上只收得了指标与点名的文件：这两样照收，别的说收不了、不叫人再跑命令，也不开口、不去连 Docker
func TestRun_SystemThatReadsLess(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "app.log")
	appendLine(t, app, "装好之前的")
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsAll, Docker: true, Apps: true, Files: []string{app}})
	s := testSettings(t, m)
	allow(t, s, app)
	on := ownOnlySystem()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, s, on, sight.View{}) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("停的时候：%v", err)
		}
	}()
	began := time.Now()
	m.reported(t, "revision=r1", "system=darwin", "model="+on.model, "arch="+runtime.GOARCH, "timers=unsupported", "logs=unsupported", "docker=unsupported", "apps=unsupported", "file=ok "+app, "rerun=false")
	if took := time.Since(began); took > settleWithin-2*time.Second {
		t.Errorf("过了 %s 才报：在等这种系统上没有的东西", took)
	}
	appendLine(t, app, "第一条")
	eventually(t, 30*time.Second, func() error { return m.hasLogs("第一条") })
	if len(m.got("node_load1")) == 0 {
		t.Error("没有指标")
	}
	m.with(func(m *fakeMaster) {
		for name := range m.metrics {
			if strings.HasPrefix(name, "node_systemd_") || strings.HasPrefix(name, "atlhyper_script_") {
				t.Errorf("还在看脚本：%s", name)
			}
		}
	})
	for _, file := range []string{s.inState(machineconfig.AppsStateDir) + "/ports", s.inState(machineconfig.DockerStateDir) + "/docker.sock"} {
		if _, err := os.Stat(file); err == nil {
			t.Errorf("不收的也动了：%s", file)
		}
	}
}

// Linux 的报告一个字不多
func TestThisSystem(t *testing.T) {
	on := thisSystem()
	if runtime.GOOS == "linux" && on != (system{}) {
		t.Errorf("%+v", on)
	}
	if runtime.GOOS == machine.SystemMac && (on.name != machine.SystemMac || !on.ownOnly || !strings.Contains(on.model, "Apple")) {
		t.Errorf("%+v", on)
	}
	t.Logf("报给主控的：%+v", on)
}

func TestLoadSettings_PlacesBySystem(t *testing.T) {
	t.Setenv("ATLHYPER_TO", "https://master.example.com")
	t.Setenv("ATLHYPER_TOKEN", testToken)
	t.Setenv("ATLHYPER_GRANTED", "journal,docker")
	for system, want := range map[string][]string{
		"linux":           {"/etc/atlhyper-machine/files", "/var/lib", "/var/lib/atlhyper-machine-runs/*", "/run/atlhyper-machine", "/opt/atlhyper-machine", "/var/run/docker.sock", ""},
		machine.SystemMac: {"/etc/atlhyper-machine/files", "/var/db", "/var/db/atlhyper-machine-runs/*", "/var/db/atlhyper-machine-run", "/opt/atlhyper-machine", "", "/var/log/atlhyper-machine/agent.log"},
	} {
		s, err := loadSettings(system, t.TempDir())
		if got := []string{s.NamedFiles, s.StateRoot, s.Runs, s.RuntimeDir, s.Programs, s.Docker, s.LogFile}; err != nil || !slices.Equal(got, want) || !slices.Equal(s.Granted, []string{"journal", "docker"}) {
			t.Errorf("%s：%q %v", system, got, err)
		}
	}
	t.Setenv("ATLHYPER_TOKEN", "")
	for _, system := range []string{"linux", machine.SystemMac} {
		if _, err := loadSettings(system, t.TempDir()); err == nil || !strings.Contains(fmt.Sprint(err), "ATLHYPER_TOKEN") {
			t.Errorf("%s 上没有令牌也起得来：%v", system, err)
		}
	}
}

// Mac 上安装脚本写下的两份由程序自己读；环境变量里另写了的以那里为准；读不了的说出来，⛔ 不把里面的内容带出来
func TestLoadSettings_WrittenByTheScript(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"connection.env": "ATLHYPER_TO=https://master.example.com\nATLHYPER_TOKEN=" + testToken + "\n", "agent.env": "ATLHYPER_GRANTED_FOR=ab12\nATLHYPER_GRANTED=\nATLHYPER_UPDATES=ready\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"ATLHYPER_TO", "ATLHYPER_TOKEN"} { // 记下原来的，测完放回去
		t.Setenv(key, "")
		_ = os.Unsetenv(key)
	}
	s, err := loadSettings(machine.SystemMac, dir)
	if err != nil || s.Master != "https://master.example.com" || s.Token != testToken || s.GrantedFor != "ab12" || len(s.Granted) != 0 || s.Updater != machine.UpdaterReady {
		t.Errorf("%v；收什么那一份 %q，能不能更新 %q", err, s.GrantedFor, s.Updater)
	}
	if _, err := loadSettings("linux", dir); err == nil {
		t.Error("Linux 上也自己去读了：那边由 systemd 交过来")
	}
	t.Setenv("ATLHYPER_TO", "https://other.example.com")
	if s, err = loadSettings(machine.SystemMac, dir); err != nil || s.Master != "https://other.example.com" || s.Token != testToken {
		t.Errorf("%v；地址 %s", err, s.Master)
	}
	if err := os.Mkdir(filepath.Join(dir, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(filepath.Join(dir, "connection.env")), os.Rename(filepath.Join(dir, "x"), filepath.Join(dir, "connection.env"))); err != nil {
		t.Fatal(err)
	}
	_ = os.Unsetenv("ATLHYPER_TO")
	if _, err := loadSettings(machine.SystemMac, dir); err == nil || !strings.Contains(err.Error(), "connection.env") || strings.Contains(err.Error(), testToken) {
		t.Errorf("读不了令牌那一份，要说是哪个文件读不了，不是说没有给：%v", err)
	}
}

// 安装脚本在 Mac 上把东西放在哪，与程序自己去找的是同一处
func TestLoadSettings_SamePlacesAsTheScript(t *testing.T) {
	t.Setenv("ATLHYPER_TO", "https://master.example.com")
	t.Setenv("ATLHYPER_TOKEN", testToken)
	s, err := loadSettings(machine.SystemMac, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	places := map[string]string{}
	for _, file := range []string{"install.sh", "install-mac.sh"} { // Mac 上后一份盖过前一份
		content, err := os.ReadFile("../../atlhyper_master_v2/machines/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(content)) {
			if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.HasPrefix(value, "/") {
				places[name], _, _ = strings.Cut(value, " ")
			}
		}
	}
	for name, got := range map[string]string{"SETTINGS": macSettings, "PROGRAMS": s.Programs, "RUNTIME": s.RuntimeDir, "STATE": s.inState(machineconfig.StateDir)} {
		if places[name] != got {
			t.Errorf("%s：脚本里是 %q，程序去找 %q", name, places[name], got)
		}
	}
	if s.NamedFiles != places["SETTINGS"]+"/files" || s.LogFile != places["LOGS"]+"/agent.log" {
		t.Errorf("名单 %s，自己说的话 %s", s.NamedFiles, s.LogFile)
	}
}
