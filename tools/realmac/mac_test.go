//go:build realmac

package realmac

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

var built = flag.String("built", "", "build.sh 编好的那几样放在哪个目录")

const (
	program  = "/opt/atlhyper-machine/bin/atlhyper-agent"
	agentJob = "system/atlhyper-machine-agent"
	runs     = "/var/db/atlhyper-machine-run"
	logFile  = "/var/log/atlhyper-machine/agent.log"
	demo     = "/Users/Shared/demo-app"
	// findAgent 平时跑着的那个。只按用户找不行：系统替每个用户另起几个自己的（distnoted 之类）
	findAgent = "pgrep -P 1 -u _atlhyper -x atlhyper-agent"
)

// outsideMac 把跑测试的这台 Mac 自己当成一台外面的机器
type outsideMac struct {
	*localMaster
	*station
	script, id, token string
	installed         time.Time // 装好的时刻
}

func TestMacOutside(t *testing.T) {
	m := &outsideMac{localMaster: newLocalMaster(t, *built), script: filepath.Join(t.TempDir(), "atlhyper-machine.sh")}
	m.carry(t, "none")
	m.station = keepTaking(t, m.stationURL, m.clusterToken)
	steps := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"登记", m.register},
		{"连不上、令牌不对、主控没有带 Mac 用的程序时说清卡在哪，什么都没有留下", m.refused},
		{"照页面给的命令装上", m.install},
		{"指标与点名的日志到了，名字与 Linux 的一样，数与系统说的对得上", m.arrived},
		{"每个程序用了多少：别的用户的也看得到，参数一个字都没有送出来", m.programs},
		{"跑的那个用户什么都改不了，令牌别的用户看不到", m.unprivileged},
		{"断开一阵、中间还重启一次，补传的一次不少、不重", m.cutOff},
		{"关机再开机，自己起来接着送", m.reboot},
		{"再跑一次命令也行，换掉的令牌不认；多点名的文件从那一刻起送", m.again},
		{"从网页更新，换到一半关机：起来以后换回原来的", m.interrupted},
		{"从网页更新：换成新的一版，指标没断、不重", m.updateFromWeb},
		{"从网页更新：起不来的一版自动换回来，说得出为什么", m.updateThatFails},
		{"再跑一次的命令：安装脚本改过的、冒充的、更旧的都不跑，什么都没有变", m.refusesOtherScripts},
		{"没有签名的、改过的、更旧的都不换；没有特权的那个用户自己也换不了程序", m.refusesOthers},
		{"安装时可以关掉从网页更新，也可以再打开", m.updatesOff},
		{"自己说的话那个文件不会一直变大", m.logStaysSmall},
		{"拿掉之后什么都不剩", m.removed},
	}
	for i, step := range steps {
		if !t.Run(step.name, step.run) && i < 3 { // 装上以后的几步，一步没过也接着看后面的：排一次 Mac 机器不容易
			return
		}
	}
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func shell(t *testing.T, command string) string {
	t.Helper()
	out, err := exec.Command("bash", "-c", command).CombinedOutput()
	if err != nil {
		t.Fatalf("%s：%v\n%s", command, err, out)
	}
	return strings.TrimSpace(string(out))
}

func appendLine(t *testing.T, file, line string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func (m *outsideMac) register(t *testing.T) {
	if err := os.MkdirAll(demo, 0o755); err != nil {
		t.Fatal(err)
	}
	appendLine(t, demo+"/app.log", "装好之前的")
	appendLine(t, demo+"/closed.log", "别的用户读不了的")
	if err := os.Chmod(demo+"/closed.log", 0o600); err != nil {
		t.Fatal(err)
	}
	var issued model.MachineIssued
	eventually(t, time.Minute, func() error {
		// 登记时还不知道是不是 Mac：收不了的也都选上
		return m.call(http.MethodPost, "/api/v2/machines", model.MachineAddInput{ClusterID: clusterID, Name: "mac-1",
			Collect: model.MachineCollect{Logs: "warning", Docker: true, Apps: true, Files: []string{demo + "/app.log", demo + "/closed.log"}}}, &issued)
	})
	m.id, m.token = issued.Machine.ID, issued.Token
}

// run 照页面给的命令：先下载脚本，再用 sudo 跑
func (m *outsideMac) run(to, token string) (string, error) {
	if runtime.GOOS != machine.SystemMac {
		return "", fmt.Errorf("只在 Mac 上装")
	}
	command := fmt.Sprintf("curl -fsSLo %[1]s %[2]s/machines/install.sh && sudo sh %[1]s --to %[3]s --token %[4]s", m.script, m.url(), to, token)
	out, err := exec.Command("bash", "-c", command).CombinedOutput()
	return strings.ReplaceAll(string(out), token, "<token>"), err
}

func (m *outsideMac) refused(t *testing.T) {
	refuse := func(name, to, token, says string) {
		out, err := m.run(to, token)
		if err == nil || !strings.Contains(out, "Not installed: ") || !strings.Contains(out, says) {
			t.Errorf("%s：%v\n%s", name, err, out)
		}
	}
	refuse("主控没有带 Mac 用的程序", m.url(), m.token, "this AtlHyper has no program for Macs")
	m.carry(t, "ci")
	refuse("令牌不对", m.url(), "atlm_"+strings.Repeat("A", 43), "the token is not accepted")
	refuse("名字解析不了", "http://atlhyper.invalid", m.token, "cannot be resolved")
	refuse("连不上", "http://127.0.0.1:9", m.token, "cannot be reached")
	refuse("不像地址", "atlhyper.example.com", m.token, "is not an address")
	if left := leftovers(t); len(left) > 0 {
		t.Errorf("还留着 %q", left)
	}
}

// leftovers 这台 Mac 上还有它的什么（下载下来的脚本除外）：一样一个名字
func leftovers(t *testing.T) map[string]string {
	t.Helper()
	places := "/private/etc /opt /private/var/db /private/var/log /private/var/root /Library/LaunchDaemons /Library/LaunchAgents /Library/Logs /Library/Preferences /usr/local /private/tmp"
	left := map[string]string{
		"文件":   shell(t, "sudo find "+places+" -iname '*atlhyper*' 2>/dev/null || true"),
		"用户、组": shell(t, "dscl . -list /Users | grep -i atlhyper; dscl . -list /Groups | grep -i atlhyper; true"),
		"进程":   shell(t, "ps -axo user=,command= | grep -E '^ *(_atlhyper|499) ' || true"),
	}
	for _, job := range []string{"agent", "update"} {
		if exec.Command("sudo", "launchctl", "print", "system/atlhyper-machine-"+job).Run() == nil {
			left["launchd 里的登记"] += job + " "
		}
	}
	for what, found := range left {
		if found == "" {
			delete(left, what)
		}
	}
	return left
}

func (m *outsideMac) install(t *testing.T) {
	began := time.Now()
	out, err := m.run(m.url(), m.token)
	t.Logf("用了 %s\n%s", time.Since(began).Round(time.Second), out)
	if err != nil {
		t.Fatal(err)
	}
	m.installed = time.Now()
	for _, sentence := range []string{`"mac-1" is sending its metrics`, "is not encrypted", "This is a Mac: ", "Collecting " + demo + "/app.log.", "Not allowed to read " + demo + "/closed.log."} {
		if !strings.Contains(out, sentence) {
			t.Errorf("没有说 %q", sentence)
		}
	}
	t.Logf("装上的：\n%s", shell(t, "sudo ls -leR /opt/atlhyper-machine /etc/atlhyper-machine /var/db/atlhyper-machine* /var/log/atlhyper-machine /Library/LaunchDaemons; dscl . -read /Users/_atlhyper; dscl . -read /Groups/_atlhyper"))
}

func (m *outsideMac) arrived(t *testing.T) {
	appendLine(t, demo+"/app.log", "装好以后的第一条")
	appendLine(t, demo+"/closed.log", "这一条不该收")
	eventually(t, 2*time.Minute, func() error {
		if n := len(m.got("node_load1")); n < 3 {
			m.mu.Lock()
			defer m.mu.Unlock()
			return fmt.Errorf("指标来了 %d 次；取的那一边最近一次出错：%v", n, m.last)
		}
		if n, path := m.times("装好以后的第一条"); n != 1 || path != demo+"/app.log" {
			return fmt.Errorf("日志来了 %d 次，写着是 %q 的", n, path)
		}
		return nil
	})
	for _, line := range []string{"这一条不该收", "装好之前的"} {
		if n, _ := m.times(line); n != 0 {
			t.Errorf("多收了「%s」", line)
		}
	}
	names := m.names()
	t.Logf("一共 %d 种指标：%s", len(names), strings.Join(names, " "))
	for _, name := range names {
		if !strings.HasPrefix(name, "node_") && name != metrics.MetricAgentMemory && !slices.Contains(metrics.ProgramUsageMetrics(), name) {
			t.Errorf("多送了 %s", name)
		}
	}
	for name, command := range map[string]string{"node_memory_MemTotal_bytes": "sysctl -n hw.memsize", "node_boot_time_seconds": "sysctl -n kern.boottime | sed 's/^{ sec = \\([0-9]*\\).*/\\1/'"} {
		want, _ := strconv.ParseFloat(shell(t, command), 64)
		if got := m.got(name); len(got) == 0 || got[len(got)-1].value != want {
			t.Errorf("%s 是 %v，系统说 %v", name, got, want)
		}
	}
	for _, name := range []string{"node_cpu_seconds_total", "node_memory_MemAvailable_bytes", "node_filesystem_size_bytes", "node_filesystem_avail_bytes", "node_network_receive_bytes_total", "node_disk_read_bytes_total", "node_os_info", metrics.MetricAgentMemory} {
		if len(m.got(name)) == 0 {
			t.Errorf("没有 %s", name)
		}
	}
	if len(m.station.refused) > 0 {
		t.Errorf("读不懂的：%q", m.station.refused)
	}
	one := m.detail(t, m.id)
	t.Logf("主控记下的：%s", asJSON(one))
	if one.Program.Version != "ci" || one.Program.State != "current" || one.Outdated || one.LastSeenAt == nil {
		t.Errorf("主控记下的不对：%s", asJSON(one))
	}
}

func (m *outsideMac) unprivileged(t *testing.T) {
	if who := shell(t, "ps -axo user=,nice=,command= | grep '[ ]"+program+" machine'"); strings.Join(strings.Fields(who), " ") != "_atlhyper 10 "+program+" machine" {
		t.Errorf("跑着的是 %q", who)
	}
	if mode := shell(t, "sudo stat -f '%Sp %Su %Sg' /etc/atlhyper-machine/connection.env"); mode != "-rw-r----- root _atlhyper" {
		t.Errorf("令牌那一份 %s", mode)
	}
	if exec.Command("cat", "/etc/atlhyper-machine/connection.env").Run() == nil {
		t.Error("别的用户读得到令牌")
	}
	for name, command := range map[string]string{
		"launchd 的登记": "sudo launchctl print " + agentJob,
		"进程的参数与环境":    "sudo ps -axEww -o command= | grep '[ ]*" + program + " machine'",
	} {
		if said := shell(t, command); strings.Contains(said, "atlm_") {
			t.Errorf("%s里有令牌", name) // ⛔ 不打印内容
		}
	}
	// 盘上只有一个文件里有：这一个找得到，说明找的办法管用
	if where := shell(t, "sudo grep -rlF '"+m.token+"' /etc/atlhyper-machine /Library/LaunchDaemons /opt/atlhyper-machine /var/db/atlhyper-machine /var/db/atlhyper-machine-run /var/log/atlhyper-machine 2>/dev/null || true"); where != "/etc/atlhyper-machine/connection.env" {
		t.Errorf("有令牌的文件是 %q", where)
	}
	for _, command := range []string{"echo x >>" + program, "touch /opt/atlhyper-machine/bin/x", "mv " + program + " /tmp/", "touch /opt/atlhyper-machine/trying", "echo x >>/etc/atlhyper-machine/files", "touch /etc/atlhyper-machine/x",
		"echo x >>/Library/LaunchDaemons/atlhyper-machine-update.plist", "launchctl kill SIGKILL " + agentJob, "launchctl bootout " + agentJob, "launchctl disable " + agentJob, "ln -s /etc/passwd /var/log/atlhyper-machine/x", "mv /var/log/atlhyper-machine/agent.log /tmp/", "sudo -n true"} {
		if out, err := exec.Command("sudo", "-u", "_atlhyper", "sh", "-c", command).CombinedOutput(); err == nil {
			t.Errorf("跑的那个用户做得了：%s %s", command, out)
		}
	}
	// kickstart（重来一次）不在里面：在流水线的 Mac 上试过，每个用户都做得了
	for _, args := range [][]string{{"kill", "SIGKILL", agentJob}, {"bootout", agentJob}, {"disable", agentJob}} {
		if out, err := exec.Command("launchctl", args...).CombinedOutput(); err == nil {
			t.Errorf("随便哪个用户做得了：launchctl %q %s", args, out)
		}
	}
	if shell(t, "dscl . -read /Users/_atlhyper UserShell") != "UserShell: /usr/bin/false" || exec.Command("dscl", ".", "-authonly", "_atlhyper", "").Run() == nil {
		t.Error("那个用户登录得了")
	}
	own := m.got(metrics.MetricAgentMemory)
	if len(own) == 0 || own[len(own)-1].value > 200<<20 {
		t.Errorf("它说自己用着 %v", own)
	} else {
		t.Logf("它说自己用着 %.1f MB", own[len(own)-1].value/(1<<20))
	}
	t.Logf("系统说：%s", shell(t, "pid=$("+findAgent+"); ps -o rss=,time=,etime= -p $pid; sudo vmmap -summary $pid | grep 'Physical footprint'"))
}

// cutOff 主控停掉一阵：连不上时照样收、存着，中间程序还重启一次
func (m *outsideMac) cutOff(t *testing.T) {
	time.Sleep(20 * time.Second)
	m.stop()
	cut := time.Now()
	appendLine(t, demo+"/app.log", "断开的时候写的")
	time.Sleep(50 * time.Second)
	shell(t, "sudo launchctl kill SIGTERM "+agentJob)
	time.Sleep(60 * time.Second)
	m.start(t)
	back := time.Now()
	eventually(t, 4*time.Minute, func() error {
		if n, _ := m.times("断开的时候写的"); n != 1 {
			return fmt.Errorf("断开时写的那一条来了 %d 次", n)
		}
		if points := m.got("node_load1"); points[len(points)-1].at.Before(back) {
			return fmt.Errorf("最新的一次是 %s", points[len(points)-1].at)
		}
		return nil
	})
	time.Sleep(20 * time.Second)
	m.complete(t, cut.Add(-15*time.Second), back, 60*time.Second)
}

// shutDown 像关机那样：launchd 把两个服务都停了、忘掉
func shutDown(t *testing.T) {
	t.Helper()
	for _, job := range []string{"update", "agent"} {
		_ = exec.Command("sudo", "launchctl", "bootout", "system/atlhyper-machine-"+job).Run()
	}
	eventually(t, 2*time.Minute, func() error {
		if out, _ := exec.Command("pgrep", "-fl", program).Output(); len(out) > 0 {
			return fmt.Errorf("还在跑：%s", out)
		}
		return nil
	})
}

// startUp 像开机那样：launchd 照 /Library/LaunchDaemons 里登记的都起来
func startUp(t *testing.T) {
	t.Helper()
	for _, job := range []string{"agent", "update"} {
		eventually(t, time.Minute, func() error {
			out, err := exec.Command("sudo", "launchctl", "bootstrap", "system", "/Library/LaunchDaemons/atlhyper-machine-"+job+".plist").CombinedOutput()
			if err != nil {
				return fmt.Errorf("%w：%s", err, out)
			}
			return nil
		})
	}
}

func (m *outsideMac) reboot(t *testing.T) {
	shutDown(t)
	appendLine(t, demo+"/app.log", "关着的时候写的")
	time.Sleep(5 * time.Second)
	startUp(t)
	up := time.Now()
	eventually(t, 2*time.Minute, func() error {
		if points := m.got("node_load1"); points[len(points)-1].at.Before(up) {
			return fmt.Errorf("最新的一次是 %s，%s 起来的", points[len(points)-1].at, up)
		}
		if n, _ := m.times("关着的时候写的"); n != 1 {
			return fmt.Errorf("关着时写的那一条来了 %d 次", n)
		}
		return nil
	})
}

func (m *outsideMac) again(t *testing.T) {
	var issued model.MachineIssued
	if err := m.call(http.MethodPost, "/api/v2/machines/"+m.id+"/token", struct{}{}, &issued); err != nil {
		t.Fatal(err)
	}
	if out, err := m.run(m.url(), m.token); err == nil || !strings.Contains(out, "the token is not accepted") {
		t.Errorf("换掉的令牌：%v\n%s", err, out)
	}
	m.token = issued.Token
	later := demo + "/later.log"
	appendLine(t, later, "点名之前的")
	if err := m.call(http.MethodPut, "/api/v2/machines/"+m.id, model.MachineUpdateInput{Collect: &model.MachineCollect{Logs: "warning", Docker: true, Apps: true, Programs: new(true), Files: []string{demo + "/app.log", demo + "/closed.log", later}}}, nil); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	out, err := m.run(m.url(), m.token)
	t.Logf("用了 %s\n%s", time.Since(began).Round(time.Second), out)
	if err != nil || strings.Contains(out, "Downloading") {
		t.Errorf("再跑一次：%v", err)
	}
	appendLine(t, later, "点名之后的")
	appendLine(t, demo+"/app.log", "再跑过一次之后的")
	eventually(t, time.Minute, func() error {
		for _, line := range []string{"点名之后的", "再跑过一次之后的"} {
			if n, _ := m.times(line); n != 1 {
				return fmt.Errorf("「%s」来了 %d 次", line, n)
			}
		}
		return nil
	})
	for _, line := range []string{"点名之前的", "装好之前的"} {
		if n, _ := m.times(line); n != 0 {
			t.Errorf("多收了「%s」", line)
		}
	}
}
