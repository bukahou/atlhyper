//go:build realcluster

package realcluster

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/machine"
	"AtlHyper/tools/scriptswap"
)

// 从网页更新：主控换成带着更新的一版的（newer-agents.sh），在接口上点；换成新的、换回来、不该换的都不换
const (
	installedProgram = "/opt/atlhyper-machine/bin/atlhyper-agent"
	programName      = "atlhyper-agent-linux-amd64"
)

func (m *outsideMachine) carry(t *testing.T, tag string) {
	t.Helper()
	kubectl(t, "set", "image", "deployment/atlhyper-controller", "controller=example.test/atlhyper-controller:"+tag, "--namespace", "atlhyper")
	kubectl(t, "rollout", "status", "deployment", "atlhyper-controller", "--namespace", "atlhyper", "--timeout=180s")
	eventually(t, time.Minute, func() error { // Pod 好了，ClusterIP 指过去还要晚一点
		_, err := m.list()
		return err
	})
	m.takenIn(t)
}

// takenIn 等到主控认得这台机器那个集群的 Station 在收数据：主控换过之后它要重新连上。安装脚本问的是同一处，它最多等两分钟
func (m *outsideMachine) takenIn(t *testing.T) {
	t.Helper()
	eventually(t, 3*time.Minute, func() error {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, m.master+machine.StatusPath, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+m.token)
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		said, err := io.ReadAll(resp.Body)
		if err == nil && !strings.Contains("\n"+string(said), "\nstation=true\n") {
			err = fmt.Errorf("主控说 %s：%s", resp.Status, said)
		}
		return err
	})
}

func (m *outsideMachine) program(t *testing.T) model.MachineProgram {
	t.Helper()
	return m.detail(t).Machine.Program
}

// update 等主控说能换，点一下，等它做完
func (m *outsideMachine) update(t *testing.T) model.MachineProgram {
	t.Helper()
	eventually(t, 4*time.Minute, func() error {
		if p := m.program(t); p.State != "web" || !p.CanUpdate {
			return fmt.Errorf("现在 %s", asJSON(p))
		}
		return nil
	})
	if err := m.post("/api/v2/machines/"+m.id+"/program/update", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	var p model.MachineProgram
	eventually(t, 12*time.Minute, func() error {
		if p = m.program(t); p.Update == nil || p.Update.Phase != "done" && p.Update.Phase != "failed" {
			return fmt.Errorf("现在 %s", asJSON(p.Update))
		}
		return nil
	})
	t.Logf("%s\n%s", asJSON(p), shell(t, "sudo journalctl --no-pager --output=cat --lines=20 --unit=atlhyper-machine-update.service"))
	return p
}

// onlyOne 换完之后只剩一份程序，负责换的那个服务停着，平时跑着的那个还是没有特权
func (m *outsideMachine) onlyOne(t *testing.T, version string) {
	t.Helper()
	if programs := shell(t, "ls /opt/atlhyper-machine/bin"); programs != "atlhyper-agent" {
		t.Errorf("留下了：%s", programs)
	}
	if got := shell(t, installedProgram+" version"); got != version {
		t.Errorf("用着的是 %s，要 %s", got, version)
	}
	if owner := shell(t, "stat --format='%a %U' "+installedProgram); owner != "755 root" {
		t.Errorf("程序是 %s", owner)
	}
	if left := shell(t, "sudo ls /var/lib/private/atlhyper-machine | grep ^update- || true"); left != "" {
		t.Errorf("下载的没有删：%s", left)
	}
	m.unprivileged(t)
}

func (m *outsideMachine) updateFromWeb(t *testing.T) {
	if p := m.program(t); p.Version != "ci" || p.State != "current" {
		t.Fatalf("一开始 %s", asJSON(p))
	}
	var err error
	if m.kept, err = os.MkdirTemp("", "older-agent"); err != nil { // 装着的这一版，后面当「更旧的」用
		t.Fatal(err)
	}
	m.download(t, m.kept)
	m.downloadScript(t, m.kept)
	m.carry(t, "ci-newer")
	const settings = "sudo sha256sum /etc/atlhyper-machine/connection.env /etc/atlhyper-machine/agent.env /etc/atlhyper-machine/files"
	before := shell(t, settings)
	began := time.Now()
	p := m.update(t)
	if p.Update.Phase != "done" || p.Version != "ci-newer" || p.State != "current" || p.Update.From != "ci" {
		t.Fatalf("没有换成：%s", asJSON(p))
	}
	if after := shell(t, settings); after != before {
		t.Errorf("换程序改了机器上的设置，或准许读哪些文件的名单：\n%s\n%s", before, after)
	}
	m.onlyOne(t, "ci-newer")
	time.Sleep(30 * time.Second)
	m.complete(t, began.Add(-time.Minute), time.Now().Add(-20*time.Second), 45) // 停下旧的、起来新的那一下会晚一两次
}

func (m *outsideMachine) updateThatFails(t *testing.T) {
	m.carry(t, "ci-broken")
	began := time.Now()
	p := m.update(t)
	if p.Update.Phase != "failed" || p.Update.Reason != "exited" || p.Update.Version != "ci-broken" || p.Version != "ci-newer" {
		t.Fatalf("起不来的一版：%s", asJSON(p))
	}
	m.onlyOne(t, "ci-newer")
	time.Sleep(30 * time.Second)
	m.complete(t, began.Add(-time.Minute), time.Now().Add(-20*time.Second), 60)
	if one := m.detail(t).Machine; one.State != model.MachineOK || one.Outdated {
		t.Errorf("换回来以后：%s", asJSON(one))
	}
}

// download 主控现在带着的程序（解开）与它的发布说明
func (m *outsideMachine) download(t *testing.T, dir string) {
	t.Helper()
	for _, ext := range []string{"gz", "release"} {
		shell(t, fmt.Sprintf("curl -fsS -o %s/%s.%s %s/machines/%s.%s", dir, programName, ext, m.master, programName, ext))
	}
	shell(t, fmt.Sprintf("gzip -dc %[1]s/%[2]s.gz >%[1]s/program && mv %[1]s/%[2]s.release %[1]s/release", dir, programName))
}

// refusesOthers 当成平时跑着的那个服务已经让人控制了：它放什么、写什么，换不换只看签名；它自己也改不了程序
func (m *outsideMachine) refusesOthers(t *testing.T) {
	newer := t.TempDir() // 主控现在带着的：签过名，比装着的新
	m.download(t, newer)
	before := shell(t, "sha256sum "+installedProgram)
	started := shell(t, "systemctl show --property=ActiveEnterTimestampMonotonic "+agentUnit)
	offer := func(change string) string {
		t.Helper()
		last := shell(t, "cat /opt/atlhyper-machine/outcome")
		shell(t, `set -e; state=/var/lib/private/atlhyper-machine; dir=$(mktemp -d); cp `+newer+`/program `+newer+`/release $dir/; cd $dir; `+change+`
sudo rm -rf $state/update-program $state/update-release; sudo cp -P program $state/update-program; sudo cp -P release $state/update-release
sudo chown -h atlhyper-machine $state/update-program $state/update-release; rm -rf $dir; sudo -u atlhyper-machine touch /run/atlhyper-machine/update-request`)
		var said string
		eventually(t, time.Minute, func() error {
			if said = shell(t, "cat /opt/atlhyper-machine/outcome"); said == last {
				return fmt.Errorf("还没有动：%s", said)
			}
			return nil
		})
		return said
	}
	for _, c := range []struct{ name, change, reason string }{
		{"没有签名", "sed -i /^signature=/d release", "unsigned"},
		{"改过说明", "sed -i s/^version=.*/version=ci-other/ release", "signature"},
		{"改过程序", "printf x >>program", "damaged"},
		{"换成别的程序", "cp /bin/true program", "damaged"},
		{"更旧的，签过名", "cp " + m.kept + "/program " + m.kept + "/release .", "older"},
		{"软链接", "rm program; ln -s /etc/shadow program", "damaged"},
	} {
		if said := offer(c.change); !strings.Contains(said, "result=kept\n") || !strings.Contains(said, "reason="+c.reason+"\n") {
			t.Errorf("%s：%s", c.name, said)
		}
	}
	for _, command := range []string{"echo x >>" + installedProgram, "touch /opt/atlhyper-machine/bin/x", "mv " + installedProgram + " /tmp/", "touch /opt/atlhyper-machine/trying", "echo x >>/etc/systemd/system/atlhyper-machine-update.service", "systemctl start atlhyper-machine-update.service"} {
		if out, err := exec.Command("sudo", "-u", "atlhyper-machine", "sh", "-c", command).CombinedOutput(); err == nil {
			t.Errorf("平时跑着的那个用户做得了：%s %s", command, out)
		}
	}
	if after := shell(t, "sha256sum "+installedProgram); after != before {
		t.Errorf("程序变了：%s → %s", before, after)
	}
	if again := shell(t, "systemctl show --property=ActiveEnterTimestampMonotonic "+agentUnit); again != started {
		t.Error("没有换，平时跑着的那个却重启了")
	}
	_ = os.RemoveAll(m.kept)
	m.carry(t, "ci-newer") // 后面几步还要照页面的命令再装
}

// downloadScript 主控现在给的安装脚本与它的说明
func (m *outsideMachine) downloadScript(t *testing.T, dir string) {
	t.Helper()
	for _, file := range []string{machine.InstallScriptFile, machine.InstallScriptRelease} {
		shell(t, fmt.Sprintf("curl -fsS -o %s/%s %s%s%s", dir, file, m.master, machine.ProgramsPath, file))
	}
}

// rerun 页面给装过的机器的那一条，照着跑：由装着的程序核对过安装脚本再跑
func (m *outsideMachine) rerun(t *testing.T, options string) (string, error) {
	t.Helper()
	var command string
	eventually(t, 3*time.Minute, func() error { // 装上、换过主控之后它再报一次
		if command = m.detail(t).Machine.RerunCommand; command != machine.RerunCommand {
			return fmt.Errorf("页面给的是 %q", command)
		}
		return nil
	})
	out, err := exec.Command("bash", "-c", command+" "+options).CombinedOutput()
	return string(out), err
}

// refusesOtherScripts 当成主控已经让人控制了：它给什么脚本、说什么，跑不跑只看签名
func (m *outsideMachine) refusesOtherScripts(t *testing.T) {
	read := func(file string) []byte {
		content, err := os.ReadFile(m.kept + "/" + file)
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	const connection = "/etc/atlhyper-machine/connection.env"
	const state = "sudo sha256sum /etc/atlhyper-machine/* " + installedProgram + "; sudo ls -a /opt /opt/atlhyper-machine; systemctl show --property=ActiveEnterTimestampMonotonic " + agentUnit
	mark := t.TempDir() + "/ran"
	before := shell(t, state)
	for _, swap := range scriptswap.Swaps(mark, scriptswap.Given{ProgramRelease: read("release"), OlderScript: read(machine.InstallScriptFile), OlderSign: read(machine.InstallScriptRelease)}) {
		to := scriptswap.Between(t, m.master, swap)
		shell(t, fmt.Sprintf(`sudo cp -p %[1]s /root/connection.kept; sudo sh -c 'sed "s|^ATLHYPER_TO=.*|ATLHYPER_TO=%[2]s|" /root/connection.kept >%[1]s'`, connection, to))
		out, err := exec.Command("bash", "-c", machine.RerunCommand).CombinedOutput()
		shell(t, "sudo mv /root/connection.kept "+connection)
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
func (m *outsideMachine) updatesOff(t *testing.T) {
	units := func() string { return shell(t, "ls /etc/systemd/system | grep atlhyper-machine-update || true") }
	out, err := m.rerun(t, "--no-remote-updates")
	t.Logf("%s", out)
	if err != nil || !strings.Contains(out, "It is signed by the AtlHyper project") || !strings.Contains(out, "The program is already the right one.") {
		t.Fatalf("用装着的程序再跑一次：%v", err)
	}
	if left := units(); left != "" {
		t.Errorf("关掉了还留着 %s", left)
	}
	m.carry(t, "ci-broken")
	eventually(t, 4*time.Minute, func() error {
		if p := m.program(t); p.State != "by_command" || p.Why != "turned_off" || p.CanUpdate {
			return fmt.Errorf("现在 %s", asJSON(p))
		}
		return nil
	})
	m.carry(t, "ci-newer")
	shell(t, "sudo sh "+m.script+" --update --remote-updates")
	if units() == "" {
		t.Error("没有再打开")
	}
}
