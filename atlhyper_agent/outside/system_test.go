package outside

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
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
	go func() { done <- run(ctx, s, on) }()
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
		"linux":           {"/etc/atlhyper-machine/files", "/var/lib", "/var/lib/atlhyper-machine-runs/*", "/run/atlhyper-machine", "/opt/atlhyper-machine", "/var/run/docker.sock"},
		machine.SystemMac: {"/etc/atlhyper-machine/files", "/var/db", "/var/db/atlhyper-machine-runs/*", "/var/db/atlhyper-machine-run", "/opt/atlhyper-machine", ""},
	} {
		s, err := loadSettings(system)
		if got := []string{s.NamedFiles, s.StateRoot, s.Runs, s.RuntimeDir, s.Programs, s.Docker}; err != nil || !slices.Equal(got, want) || !slices.Equal(s.Granted, []string{"journal", "docker"}) {
			t.Errorf("%s：%q %v", system, got, err)
		}
	}
	t.Setenv("ATLHYPER_TOKEN", "")
	for _, system := range []string{"linux", machine.SystemMac} {
		if _, err := loadSettings(system); err == nil || !strings.Contains(fmt.Sprint(err), "ATLHYPER_TOKEN") {
			t.Errorf("%s 上没有令牌也起得来：%v", system, err)
		}
	}
}
