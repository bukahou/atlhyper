package outside

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 编出来的程序自己跑起来：名单由它写，指标与点名的文件到得了主控，停得干净；用多少内存与处理器写在日志里
func TestMac_BuiltProgram(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	program, app, secret := filepath.Join(dir, "atlhyper-agent"), filepath.Join(dir, "app.log"), filepath.Join(dir, "secret.env")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", program, "AtlHyper/cmd/atlhyper_agent").CombinedOutput(); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	appendLine(t, app, "装好之前的")
	appendLine(t, secret, "password=before")
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsWarning, Docker: true, Apps: true, Files: []string{app, secret}})
	s := testSettings(t, m)
	named := exec.CommandContext(t.Context(), program, "named-files")
	named.Stdin = strings.NewReader(app + "\n")
	list, err := named.Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.NamedFiles, list, 0o644); err != nil {
		t.Fatal(err)
	}

	said, err := os.Create(filepath.Join(dir, "said"))
	if err != nil {
		t.Fatal(err)
	}
	defer said.Close()
	run := exec.CommandContext(t.Context(), program, "machine")
	run.Stdout, run.Stderr = said, said
	run.Env = append(os.Environ(), "ATLHYPER_TO="+m.URL, "ATLHYPER_TOKEN="+testToken, "ATLHYPER_STATE_ROOT="+s.StateRoot, "ATLHYPER_RUNTIME_DIR="+s.RuntimeDir,
		"ATLHYPER_NAMED_FILES="+s.NamedFiles, "GOMEMLIMIT="+strconv.Itoa(machineconfig.GoMemoryMiB)+"MiB")
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = run.Process.Kill()
		if t.Failed() {
			text, _ := os.ReadFile(said.Name())
			t.Logf("它说的：%s", text)
		}
	}()
	m.reported(t, "system=darwin", "timers=unsupported", "logs=unsupported", "docker=unsupported", "apps=unsupported", "file=ok "+app, "file=not_allowed "+secret)
	appendLine(t, app, "第一条")
	appendLine(t, secret, "password=leaked")
	eventually(t, 40*time.Second, func() error {
		if n := len(m.got("node_load1")); n < 3 { // 照平时的，十五秒一次
			return fmt.Errorf("指标来了 %d 次", n)
		}
		return m.hasLogs("第一条")
	})
	usage, err := exec.CommandContext(t.Context(), "ps", "-o", "rss=,time=,etime=", "-p", strconv.Itoa(run.Process.Pid)).Output()
	f := strings.Fields(string(usage))
	if err != nil || len(f) != 3 {
		t.Fatalf("%q %v", usage, err)
	}
	kib, _ := strconv.Atoi(f[0])
	// 活动监视器里写的「内存」是 footprint 那个数：ps 的把程序文件里读进来的也算上，系统要用时随时收回
	footprint, _ := exec.CommandContext(t.Context(), "sh", "-c", "vmmap -summary "+strconv.Itoa(run.Process.Pid)+" | grep 'Physical footprint'").Output()
	t.Logf("内存 %d MB（ps），%s，跑了 %s，用了处理器 %s", kib>>10, strings.Join(strings.Fields(string(footprint)), " "), f[2], f[1])
	if kib == 0 || kib>>10 > machineconfig.ServiceMemoryMiB/2 {
		t.Errorf("内存 %d MB", kib>>10)
	}
	if err := run.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- run.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("停的时候：%v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("二十秒没有停下来")
	}
	m.with(func(m *fakeMaster) {
		t.Logf("报上来的：\n%s", m.report)
		for name := range m.metrics {
			if !strings.HasPrefix(name, "node_") && name != metrics.MetricAgentMemory && !slices.Contains(metrics.ProgramUsageMetrics(), name) {
				t.Errorf("多送了 %s", name)
			}
		}
	})
}
