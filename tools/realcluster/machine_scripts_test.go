//go:build realcluster

package realcluster

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/machines/scripts"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

// 机器上的脚本：两个 systemd 定时器（一个成功、一个失败），cron 的两行（root 的、别的用户的），手工跑一次失败的
const (
	demoCron = "/etc/cron.d/atlhyper-demo"
	runPath  = "/usr/local/bin/atlhyper-run"
)

// asRoot 把 content 写进 path
func asRoot(t *testing.T, path, content string) {
	t.Helper()
	cmd := exec.Command("sudo", "tee", path)
	cmd.Stdin = strings.NewReader(content)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("写 %s：%v %s", path, err, out)
	}
}

func demoTimer(t *testing.T, name, command string) {
	t.Helper()
	asRoot(t, "/etc/systemd/system/"+name+".service", "[Service]\nType=oneshot\nExecStart="+command+"\n")
	asRoot(t, "/etc/systemd/system/"+name+".timer", "[Timer]\nOnCalendar=*:*:00\nAccuracySec=1s\n[Install]\nWantedBy=timers.target\n")
	shell(t, "sudo systemctl daemon-reload && sudo systemctl start "+name+".timer")
}

func (m *outsideMachine) scriptNamed(t *testing.T, name, user string) *model.MachineScript {
	t.Helper()
	list := m.detail(t).Scripts
	i := slices.IndexFunc(list, func(s model.MachineScript) bool { return s.Name == name && s.User == user })
	if i < 0 {
		return nil
	}
	return &list[i]
}

// scriptIncidents 说脚本的事件：主体 → 现在怎样；机器自带的定时器碰巧失败了的只记下来
func (m *outsideMachine) scriptIncidents(t *testing.T) map[string]incident {
	t.Helper()
	out := map[string]incident{}
	for _, i := range m.incidents(t) {
		_, kind, name := aiops.SplitEntityKey(i.Subject)
		if kind != aiops.EntityMachineScript {
			continue
		}
		if _, item := aiops.SplitMachineItem(name); scripts.IsBuiltin(aiops.ScriptLabel(item)) {
			t.Logf("系统自带的定时器失败了：%+v", i)
			continue
		}
		out[strings.TrimPrefix(name, outside+"/")] = i
	}
	return out
}

func ongoing(i incident) bool {
	return i.State == string(aiops.StateWarning) || i.State == string(aiops.StateIncident)
}

func (m *outsideMachine) scriptsRun(t *testing.T) {
	if reads := m.detail(t).Machine.Reads; !slices.Contains(reads, model.MachineRead{What: model.MachineReadsTimers, State: model.MachineReadOK}) {
		t.Fatalf("装完说读不了定时器：%+v\n%s", reads, shell(t, "sudo journalctl --no-pager --lines=20 --output=cat --unit="+agentUnit))
	}
	demoTimer(t, "demo-good", "/bin/true")
	demoTimer(t, "demo-bad", "/bin/false")
	demoTimer(t, "demo-slow", "/bin/sleep 40") // 每分钟里跑四十秒：读的时刻不能总撞上它在跑
	asRoot(t, demoCron, fmt.Sprintf("* * * * * root %[1]s sync -- /bin/true\n* * * * * nobody %[1]s other -- /bin/true\n", runPath))
	if state, _ := exec.Command("systemctl", "is-active", "cron").Output(); strings.TrimSpace(string(state)) != "active" {
		t.Fatalf("这台机器上没有在跑的 cron：%s", state)
	}
	out, err := exec.Command("sudo", runPath, "nightly", "--", "sh", "-c", "echo output; exit 3").CombinedOutput()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 3 || string(out) != "output\n" {
		t.Errorf("加上它之后：%v %q", err, out)
	}
	want := func(name, user string, state model.ScriptState) error {
		s := m.scriptNamed(t, name, user)
		if s == nil || s.State != state {
			return fmt.Errorf("%s %s 要是 %s，现在 %s", name, user, state, asJSON(s))
		}
		return nil
	}
	eventually(t, 6*time.Minute, func() error {
		for _, err := range []error{want("demo-good", "", model.ScriptOK), want("demo-bad", "", model.ScriptFailed), want("sync", "root", model.ScriptOK), want("nightly", "root", model.ScriptFailed)} {
			if err != nil {
				return err
			}
		}
		return nil
	})
	if s := m.scriptNamed(t, "nightly", "root"); s.ExitCode == nil || *s.ExitCode != 3 || s.Seconds == nil || s.LastStartAt == nil {
		t.Errorf("手工跑的那一次 %s", asJSON(s))
	}
	if s := m.scriptNamed(t, "demo-bad", ""); s.ExitCode != nil || s.Seconds != nil {
		t.Errorf("定时器的退出码、用了多久没有来处：%s", asJSON(s))
	}
	builtin := 0
	for _, s := range m.detail(t).Scripts {
		if s.Builtin {
			builtin++
		}
		if own := strings.HasPrefix(s.Name, "demo-") || s.Kind == "cron"; own == s.Builtin {
			t.Logf("系统自带的 = %v：%s", s.Builtin, s.Name) // 认名字的，漏了哪个看这里补
		}
	}
	if builtin == 0 {
		t.Error("一个系统自带的定时器都没有认出来")
	}

	// 没有放行的用户：脚本照跑，说得清为什么没有记；放行之后就有了
	if s := m.scriptNamed(t, "other", "nobody"); s != nil {
		t.Errorf("没有放行就记了：%s", asJSON(s))
	}
	if said := shell(t, "sudo journalctl --no-pager --identifier=atlhyper-run --lines=1 --output=cat"); !strings.Contains(said, "sudo atlhyper-run --allow nobody") {
		t.Errorf("系统日志里写的 %q", said)
	}
	shell(t, "sudo "+runPath+" --allow nobody")
	if mode := shell(t, "stat --format='%a %U' /var/lib/atlhyper-machine-runs /var/lib/atlhyper-machine-runs/root /var/lib/atlhyper-machine-runs/nobody"); mode != "755 root\n755 root\n755 nobody" {
		t.Errorf("放记录的目录：%q", mode)
	}
	eventually(t, 4*time.Minute, func() error { return want("other", "nobody", model.ScriptOK) })

	// 失败的两个各开一件，中；好的没有
	eventually(t, 3*time.Minute, func() error {
		got := m.scriptIncidents(t)
		if len(got) != 2 || !ongoing(got["demo-bad.timer"]) || !ongoing(got["nightly"]) || got["nightly"].Severity != string(severity.Medium) {
			return fmt.Errorf("说脚本的事件 %+v", got)
		}
		return nil
	})
	shell(t, "sudo "+runPath+" nightly -- /bin/true")
	demoTimer(t, "demo-bad", "/bin/true")
	eventually(t, 5*time.Minute, func() error {
		got := m.scriptIncidents(t)
		if len(got) != 2 || ongoing(got["demo-bad.timer"]) || ongoing(got["nightly"]) {
			return fmt.Errorf("跑成功之后 %+v", got)
		}
		return nil
	})
	eventually(t, 5*time.Minute, func() error {
		if s := m.scriptNamed(t, "sync", "root"); s == nil || s.EverySeconds == nil || s.Runs < scripts.MinRuns {
			return fmt.Errorf("还说不出平时多久一次：%s", asJSON(s))
		}
		return nil
	})
	if s := m.scriptNamed(t, "sync", "root"); *s.EverySeconds < 55 || *s.EverySeconds > 65 {
		t.Errorf("每分钟一次的，说成 %d 秒", *s.EverySeconds)
	}
	eventually(t, 5*time.Minute, func() error {
		if s := m.scriptNamed(t, "demo-slow", ""); s == nil || s.Runs < 2 || s.Failures > 0 {
			return fmt.Errorf("每分钟跑四十秒的，数不到它跑完：%s", asJSON(s))
		}
		return nil
	})
	// 从这里起 cron 里没有 sync 了：后面几步做完之后看它有没有说没按时跑。中间断网的那一段不算
	asRoot(t, demoCron, fmt.Sprintf("* * * * * nobody %s other -- /bin/true\n", runPath))
}

func (m *outsideMachine) scriptLate(t *testing.T) {
	// 头一个周末不判，等多久也不会说它没按时跑：等到一半跨进周末的也一样，所以每看一次都认一次
	look := func() *model.MachineScript {
		s := m.scriptNamed(t, "sync", "root")
		if s == nil {
			t.Fatal("没有 sync 了")
		}
		if s.Judging == string(scripts.JudgingWeekend) {
			t.Skip("现在是看到它的头一个周末：周末不判，测不了")
		}
		return s
	}
	eventually(t, 14*time.Minute, func() error {
		s := look()
		if s.State != model.ScriptLate {
			return fmt.Errorf("现在 %s", asJSON(s))
		}
		t.Logf("说它没按时跑：%s", asJSON(s))
		return nil
	})
	eventually(t, 2*time.Minute, func() error {
		look()
		got := m.scriptIncidents(t)
		if !ongoing(got["sync"]) || got["sync"].Severity != string(severity.Medium) {
			return fmt.Errorf("说脚本的事件 %+v", got)
		}
		return nil
	})
	for name, i := range m.scriptIncidents(t) {
		if name != "sync" && ongoing(i) || !slices.Contains([]string{"sync", "nightly", "demo-bad.timer"}, name) {
			t.Errorf("不该说的说了：%s %+v", name, i)
		}
	}
	shell(t, "sudo "+runPath+" sync -- /bin/true")
	eventually(t, 5*time.Minute, func() error {
		if got := m.scriptIncidents(t); ongoing(got["sync"]) {
			return fmt.Errorf("又跑了之后 %+v", got["sync"])
		}
		return nil
	})
}

// scriptsLeft 拿掉时 cron 里还有脚本经 atlhyper-run 跑的：它要留着，不然那些脚本就不跑了；都不用了才拿掉
func (m *outsideMachine) scriptsLeft(t *testing.T, said string) {
	t.Helper()
	if !strings.Contains(said, "Kept: "+runPath) || !strings.Contains(said, demoCron) {
		t.Errorf("没有说留下了什么、为什么：%s", said)
	}
	if out := shell(t, "sudo -u nobody "+runPath+" other -- echo still runs"); out != "still runs" {
		t.Errorf("留下的那个跑不了脚本：%q", out)
	}
	shell(t, "sudo rm "+demoCron+" && sudo systemctl stop demo-good.timer demo-bad.timer demo-slow.timer && sudo rm /etc/systemd/system/demo-*")
	shell(t, "sudo systemctl daemon-reload")
}
