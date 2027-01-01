//go:build realmac

package realmac

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/machine"
	"AtlHyper/tools/scriptswap"
)

// ask 等主控说能换，点一下
func (m *outsideMac) ask(t *testing.T) {
	t.Helper()
	eventually(t, 4*time.Minute, func() error {
		if p := m.detail(t, m.id).Program; p.State != "web" || !p.CanUpdate {
			return fmt.Errorf("现在 %s", asJSON(p))
		}
		return nil
	})
	if err := m.call(http.MethodPost, "/api/v2/machines/"+m.id+"/program/update", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
}

// ended 等这一次做完
func (m *outsideMac) ended(t *testing.T) model.MachineProgram {
	t.Helper()
	began := time.Now()
	var p model.MachineProgram
	eventually(t, 12*time.Minute, func() error {
		if p = m.detail(t, m.id).Program; p.Update == nil || p.Update.Phase != "done" && p.Update.Phase != "failed" {
			return fmt.Errorf("现在 %s", asJSON(p.Update))
		}
		return nil
	})
	t.Logf("用了 %s：%s\n%s", time.Since(began).Round(time.Second), asJSON(p), shell(t, "sudo tail -n 20 /var/log/atlhyper-machine/update.log; cat /opt/atlhyper-machine/outcome"))
	return p
}

// onlyOne 换完之后只剩一份程序，主人没有变，平时跑着的还是没有特权的那个用户
func (m *outsideMac) onlyOne(t *testing.T, version string) {
	t.Helper()
	if programs := shell(t, "ls /opt/atlhyper-machine/bin"); programs != "atlhyper-agent" {
		t.Errorf("留下了：%s", programs)
	}
	if got := shell(t, program+" version"); got != version {
		t.Errorf("用着的是 %s，要 %s", got, version)
	}
	if owner := shell(t, "stat -f '%Sp %Su %Sg' "+program); owner != "-rwxr-xr-x root wheel" {
		t.Errorf("程序是 %s", owner)
	}
	if left := shell(t, "sudo ls /var/db/atlhyper-machine | grep ^update- || true"); left != "" {
		t.Errorf("下载的没有删：%s", left)
	}
	m.unprivileged(t)
}

func (m *outsideMac) interrupted(t *testing.T) {
	m.carry(t, "ci-newer")
	m.ask(t)
	eventually(t, 5*time.Minute, func() error { _, err := os.Stat("/opt/atlhyper-machine/trying"); return err })
	if got := shell(t, "sleep 1; "+program+" version"); got != "ci-newer" {
		t.Fatalf("关机的时候还没有换上：%s", got)
	}
	shutDown(t)
	if said := shell(t, "cat /opt/atlhyper-machine/trying"); !strings.Contains(said, "result=trying\n") {
		t.Fatalf("关机的时候已经换完了：%s", said)
	}
	startUp(t)
	if p := m.ended(t); p.Update.Phase != "failed" || p.Update.Reason != "interrupted" || p.Version != "ci" {
		t.Errorf("起来以后：%s", asJSON(p))
	}
	m.onlyOne(t, "ci")
}

func (m *outsideMac) updateFromWeb(t *testing.T) {
	m.carry(t, "ci-newer")
	const settings = "sudo shasum -a 256 /etc/atlhyper-machine/connection.env /etc/atlhyper-machine/agent.env /etc/atlhyper-machine/files"
	before := shell(t, settings)
	began := time.Now()
	m.ask(t)
	p := m.ended(t)
	if p.Update.Phase != "done" || p.Version != "ci-newer" || p.State != "current" || p.Update.From != "ci" {
		t.Fatalf("没有换成：%s", asJSON(p))
	}
	if after := shell(t, settings); after != before {
		t.Errorf("换程序改了机器上的设置，或准许读哪些文件的名单：\n%s\n%s", before, after)
	}
	m.onlyOne(t, "ci-newer")
	time.Sleep(30 * time.Second)
	m.complete(t, began.Add(-10*time.Second), time.Now().Add(-20*time.Second), 45*time.Second) // 停下旧的、起来新的那一下会晚一两次
}

func (m *outsideMac) updateThatFails(t *testing.T) {
	m.carry(t, "ci-broken")
	began := time.Now()
	m.ask(t)
	p := m.ended(t)
	if p.Update.Phase != "failed" || p.Update.Reason != "exited" || p.Update.Version != "ci-broken" || p.Version != "ci-newer" {
		t.Fatalf("起不来的一版：%s", asJSON(p))
	}
	m.onlyOne(t, "ci-newer")
	time.Sleep(30 * time.Second)
	m.complete(t, began.Add(-10*time.Second), time.Now().Add(-20*time.Second), 60*time.Second)
}

// refusesOthers 当成平时跑着的那个服务已经让人控制了：它放什么、写什么，换不换只看签名；它自己也改不了程序
func (m *outsideMac) refusesOthers(t *testing.T) {
	given := t.TempDir()
	for _, set := range []string{"ci", "ci-broken"} { // 更旧的；签过名、比装着的新的
		shell(t, fmt.Sprintf("mkdir %[1]s/%[3]s; gzip -dc %[2]s/carried/%[3]s/*.gz >%[1]s/%[3]s/program; cp %[2]s/carried/%[3]s/atlhyper-agent-*.release %[1]s/%[3]s/release", given, *built, set))
	}
	before, running := shell(t, "shasum -a 256 "+program), shell(t, findAgent)
	for _, c := range []struct{ name, change, reason string }{
		{"没有签名", "sed -i '' /^signature=/d release", "unsigned"},
		{"改过说明", "sed -i '' s/^version=.*/version=ci-other/ release", "signature"},
		{"给别的系统的", "sed -i '' s/^os=.*/os=linux/ release", "signature"},
		{"改过程序", "printf x >>program", "damaged"},
		{"换成别的程序", "cp /usr/bin/true program", "damaged"},
		{"更旧的，签过名", "cp " + given + "/ci/program " + given + "/ci/release .", "older"},
		{"软链接", "rm program; ln -s /etc/master.passwd program", "damaged"},
	} {
		last := shell(t, "cat /opt/atlhyper-machine/outcome")
		shell(t, `set -e; state=/var/db/atlhyper-machine; dir=$(mktemp -d); cp `+given+`/ci-broken/* $dir/; cd $dir; `+c.change+`
sudo rm -rf $state/update-program $state/update-release; sudo cp -P program $state/update-program; sudo cp -P release $state/update-release
sudo chown -h _atlhyper $state/update-program $state/update-release; rm -rf $dir; sudo -u _atlhyper touch `+runs+`/update-request`)
		var said string
		eventually(t, time.Minute, func() error {
			if said = shell(t, "cat /opt/atlhyper-machine/outcome"); said == last {
				return fmt.Errorf("还没有动：%s", said)
			}
			return nil
		})
		if !strings.Contains(said, "result=kept\n") || !strings.Contains(said, "reason="+c.reason+"\n") {
			t.Errorf("%s：%s", c.name, said)
		}
	}
	if after := shell(t, "shasum -a 256 "+program); after != before {
		t.Errorf("程序变了：%s → %s", before, after)
	}
	if now := shell(t, findAgent); now != running {
		t.Error("没有换，平时跑着的那个却重启了")
	}
	m.unprivileged(t)
	m.carry(t, "ci-newer") // 后面还要照页面的命令再装
}

// refusesOtherScripts 当成主控已经让人控制了：它给什么脚本、说什么，跑不跑只看签名。更早的一版是 build.sh 编好的 ci，装着的是 ci-newer
func (m *outsideMac) refusesOtherScripts(t *testing.T) {
	const connection = "/etc/atlhyper-machine/connection.env"
	const state = "sudo shasum -a 256 /etc/atlhyper-machine/* " + program + "; ls -a /opt/atlhyper-machine; " + findAgent
	m.carry(t, "ci")
	given := scriptswap.Given{OlderScript: []byte(shell(t, "curl -fsS "+m.url()+machine.ProgramsPath+machine.InstallScriptFile) + "\n")}
	for file, content := range map[string]*[]byte{machine.InstallScriptRelease: &given.OlderSign, machine.PlatformOf(machine.SystemMac, "arm64").ReleaseFile(): &given.ProgramRelease} {
		read, err := os.ReadFile(filepath.Join(m.built, "carried", "ci", file))
		if err != nil {
			t.Fatal(err)
		}
		*content = read
	}
	m.carry(t, "ci-newer")
	mark := t.TempDir() + "/ran"
	before := shell(t, state)
	for _, swap := range scriptswap.Swaps(mark, given) {
		to := scriptswap.Between(t, m.url(), swap)
		shell(t, fmt.Sprintf(`sudo cp -p %[1]s /var/root/connection.kept; sudo sh -c 'sed "s|^ATLHYPER_TO=.*|ATLHYPER_TO=%[2]s|" /var/root/connection.kept >%[1]s'`, connection, to))
		out, err := exec.Command("sh", "-c", machine.RerunCommand).CombinedOutput()
		shell(t, "sudo sh -c 'cat /var/root/connection.kept >"+connection+"; rm /var/root/connection.kept'")
		if err == nil || !strings.Contains(string(out), swap.Says) || !strings.Contains(string(out), "Nothing on this machine was changed.") {
			t.Errorf("%s：%v\n%s", swap.Name, err, out)
		}
		if _, err := os.Lstat(mark); err == nil {
			t.Fatalf("%s：跑了\n%s", swap.Name, out)
		}
	}
	if after := shell(t, state); after != before {
		t.Errorf("机器上变了：\n%s\n%s", before, after)
	}
}

// updatesOff 安装时关掉从网页更新：那个服务没有了，页面说得出要到机器上跑；再打开又有了
func (m *outsideMac) updatesOff(t *testing.T) {
	update := func(more string) {
		out, err := exec.Command("sudo", "sh", m.script, "--update", more).CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatal(err)
		}
	}
	there := func() bool {
		loaded := exec.Command("sudo", "launchctl", "print", "system/atlhyper-machine-update").Run() == nil
		_, err := os.Stat("/Library/LaunchDaemons/atlhyper-machine-update.plist")
		if loaded != (err == nil) {
			t.Errorf("launchd 里有没有 %t，登记的文件 %v", loaded, err)
		}
		return loaded
	}
	eventually(t, 3*time.Minute, func() error { // 换过主控之后它再报一次
		if got := m.detail(t, m.id).RerunCommand; got != machine.RerunCommand {
			return fmt.Errorf("页面给的是 %q", got)
		}
		return nil
	})
	out, err := exec.Command("sh", "-c", machine.RerunCommand+" --no-remote-updates").CombinedOutput() // 照页面给的：由装着的程序核对过安装脚本再跑
	t.Logf("%s", out)
	if err != nil || !strings.Contains(string(out), "It is signed by the AtlHyper project") {
		t.Fatalf("用装着的程序再跑一次：%v", err)
	}
	if there() {
		t.Error("关掉了还留着")
	}
	m.carry(t, "ci-broken")
	eventually(t, 4*time.Minute, func() error {
		if p := m.detail(t, m.id).Program; p.State != "by_command" || p.Why != "turned_off" || p.CanUpdate {
			return fmt.Errorf("现在 %s", asJSON(p))
		}
		return nil
	})
	m.carry(t, "ci-newer")
	update("--remote-updates") // 主控刚重启过：等它接上，不是报没有接上
	if !there() {
		t.Error("没有再打开")
	}
}

func (m *outsideMac) logStaysSmall(t *testing.T) {
	size := func() (n int64) {
		info, err := os.Stat(logFile)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	shell(t, "yes 'a line that is long enough to fill this file' | head -c 6000000 | sudo tee -a "+logFile+" >/dev/null")
	eventually(t, 3*time.Minute, func() error {
		if n := size(); n > 2<<20 {
			return fmt.Errorf("有 %d 字节", n)
		}
		return nil
	})
	small := size()
	m.stop() // 连不上主控时它有话说
	eventually(t, 3*time.Minute, func() error {
		if size() == small {
			return fmt.Errorf("还是 %d 字节", small)
		}
		return nil
	})
	m.start(t)
	if n, empty := size(), shell(t, "sudo cat "+logFile+" | tr -dc '\\000' | wc -c | tr -d ' '"); n > 2<<20 || empty != "0" {
		t.Errorf("收拾过之后接着写：%d 字节，其中空的 %s", n, empty)
	}
}

func (m *outsideMac) removed(t *testing.T) {
	uid := strings.TrimPrefix(shell(t, "dscl . -read /Users/_atlhyper UniqueID"), "UniqueID: ")
	owned := func() string {
		return shell(t, "sudo find /private /Library /opt /Users/Shared -path /Library/Developer -prune -o -user "+uid+" -print 2>/dev/null || true")
	}
	if there := leftovers(t); len(there) != 4 || owned() == "" { // 找的办法管用，后面说没有才算数
		t.Fatalf("还装着的时候只找到 %q", there)
	}
	began := time.Now()
	out, err := exec.Command("sudo", "sh", m.script, "--remove").CombinedOutput()
	t.Logf("用了 %s\n%s", time.Since(began).Round(time.Second), out)
	if err != nil {
		t.Errorf("拿掉：%v", err)
	}
	if left := leftovers(t); len(left) > 0 {
		t.Errorf("还留着 %q", left)
	}
	if left := owned(); left != "" {
		t.Errorf("那个用户的东西还在：\n%s", left)
	}
	if out := shell(t, "sudo sh "+m.script+" --remove"); !strings.Contains(out, "Nothing of it is installed") {
		t.Errorf("再拿掉一次：%s", out)
	}
	if _, err := os.Stat(demo + "/app.log"); err != nil {
		t.Errorf("点名的那个日志也没了：%v", err)
	}
}
