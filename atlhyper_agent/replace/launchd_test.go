package replace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
)

// fakeLaunchd 记下叫它做的事；进程活没活着由它说
type fakeLaunchd struct {
	asked   []string
	running map[int]bool
	stubborn,
	silent bool // 收到 SIGTERM 也不退出；起来的是哪个进程说不出来
	next int
}

func (f *fakeLaunchd) command(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.asked = append(f.asked, line)
	switch {
	case strings.HasPrefix(line, "/usr/bin/pgrep "):
		var said []string
		for pid, up := range f.running {
			if up {
				said = append(said, fmt.Sprint(pid))
			}
		}
		if said == nil {
			return "", errors.New("exit status 1")
		}
		return strings.Join(said, "\n"), nil
	case strings.Contains(line, " kill SIGKILL "), strings.Contains(line, " kill SIGTERM ") && !f.stubborn:
		clear(f.running)
	case strings.Contains(line, " kickstart "):
		if f.silent {
			return "", errors.New("exit status 37")
		}
		f.running[f.next] = true
		return fmt.Sprintf("service spawned with pid: %d", f.next), nil
	}
	return "", nil
}

func (f *fakeLaunchd) service() *launchdService {
	s := newLaunchdService()
	s.command, s.alive, s.within = f.command, func(pid int) bool { return f.running[pid] }, 20*time.Millisecond
	return s
}

// 先好好地停，等它退出了再看起来的是哪一个；自己退出了当场知道
func TestLaunchd_Restart(t *testing.T) {
	const target = "system/atlhyper-machine-agent"
	term, kill, start := "/bin/launchctl kill SIGTERM "+target, "/bin/launchctl kill SIGKILL "+target, "/bin/launchctl kickstart -p "+target
	for name, tc := range map[string]struct {
		launchd fakeLaunchd
		want    []string
	}{
		"在跑":    {fakeLaunchd{running: map[int]bool{41: true}, next: 42}, []string{term, start}},
		"没有在跑":  {fakeLaunchd{running: map[int]bool{}, next: 42}, []string{start}},
		"一直不停下": {fakeLaunchd{running: map[int]bool{41: true}, stubborn: true, next: 42}, []string{term, kill, start}},
	} {
		f := tc.launchd
		s := f.service()
		if err := s.Restart(t.Context()); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if f.asked[0] != "/usr/bin/pgrep -P 1 -u _atlhyper -x atlhyper-agent" || !slices.Equal(f.asked[1:], tc.want) {
			t.Errorf("%s：叫它做了 %q", name, f.asked)
		}
		if exited, err := s.Exited(t.Context()); exited || err != nil {
			t.Errorf("%s：刚起来就说退出了 %v", name, err)
		}
		f.running[42] = false
		if exited, _ := s.Exited(t.Context()); !exited {
			t.Errorf("%s：退出了没有看出来", name)
		}
		for _, line := range f.asked {
			if strings.Contains(line, "launchctl print") || strings.Contains(line, "launchctl list") {
				t.Errorf("靠 %s 的输出", line)
			}
		}
	}
}

// 说不出起来的是哪个进程时不猜：不算退出，等时限内它自己证明
func TestLaunchd_UnknownProcess(t *testing.T) {
	f := fakeLaunchd{running: map[int]bool{41: true}, silent: true}
	s := f.service()
	if err := s.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	if exited, _ := s.Exited(t.Context()); exited {
		t.Error("不知道是哪个进程，却说退出了")
	}
	for text, want := range map[string]int{"service spawned with pid: 812": 812, "812\n": 812, "": 0, "812 813": 0, "no such service": 0} {
		if got := onlyNumber(text); got != want {
			t.Errorf("%q 读成了 %d", text, got)
		}
	}
}

// 以前换上过同一版、那时说过成了：那一句不能算成这一次的。Mac 上那个目录一直在，服务停了也不清
func TestReplace_HealthyOfAnEarlierTime(t *testing.T) {
	b := newBench(t)
	b.write(b.places.Healthy(), newVersion+"\n", 0o644)
	b.service = lastingRuntime{}
	b.handOver(b.signed(b.release(newProgram)), newProgram)
	if err := b.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.ended(oldProgram, ResultKept, machine.ReasonNotReaching)
}

// lastingRuntime 重启时不清那个目录，起来的什么都不说
type lastingRuntime struct{}

func (lastingRuntime) Restart(context.Context) error        { return nil }
func (lastingRuntime) Exited(context.Context) (bool, error) { return false, nil }

func TestNewReplacer_BySystem(t *testing.T) {
	mac, linux := newReplacer(machine.SystemMac), newReplacer("linux")
	if _, ok := mac.service.(*launchdService); !ok || mac.places != InstalledOnMac || mac.installed.os != "darwin" {
		t.Errorf("Mac 上 %+v", mac)
	}
	if _, ok := linux.service.(systemdService); !ok || linux.places != Installed {
		t.Errorf("Linux 上 %+v", linux)
	}
}
