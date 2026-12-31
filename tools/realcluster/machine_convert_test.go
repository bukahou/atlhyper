//go:build realcluster

package realcluster

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 早先的装法：几个官方程序、几个服务。脚本从 git 里那时候的提交取；镜像里没有它，流水线拉代码时也只拉了最新的一份
const (
	oldInstaller = "158cea3b926df1a8797c741b7d37b9a5bbbaf65e"
	oldCollector = "atlhyper-machine-collector.service"
	oldExporter  = "atlhyper-machine-node-exporter.service"
	heldWord     = "atlhyper-held-line"
)

func oldScript(t *testing.T) string {
	t.Helper()
	show := func(file string) string {
		out, err := exec.Command("git", "show", oldInstaller+":atlhyper_master_v2/machines/"+file).Output()
		if err != nil {
			t.Fatalf("取不到早先的 %s：%v", file, err)
		}
		return string(out)
	}
	if exec.Command("git", "cat-file", "-e", oldInstaller).Run() != nil {
		shell(t, "git fetch --quiet --depth=1 origin "+oldInstaller)
	}
	return strings.Replace(show("install.sh"), "@atlhyper-run.sh@\n", show("atlhyper-run.sh"), 1)
}

// installOld 装好之后挡住它往外送的，攒两分多钟的指标与几条系统日志
func (m *outsideMachine) installOld(t *testing.T) {
	file := filepath.Join(t.TempDir(), "old.sh")
	if err := os.WriteFile(file, []byte(oldScript(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sudo", "sh", file, "--to", m.master, "--token", m.token).CombinedOutput()
	if err != nil {
		t.Fatalf("主控答不了早先的脚本要的：%v\n%s", err, strings.ReplaceAll(string(out), m.token, "<token>"))
	}
	if one := m.detail(t).Machine; !one.OfficialPrograms || one.FollowsChanges || one.Outdated {
		t.Errorf("还是早先的装法，照样能用：%s", asJSON(one))
	}
	t.Logf("早先的装法用了 %s、%s", memory(t, oldCollector), memory(t, oldExporter))
	rule := "OUTPUT --protocol tcp --dport 8080 --match owner --uid-owner " + shell(t, "systemctl show --property=UID --value "+oldCollector) + " --jump DROP" // 为什么在 raw 表里见 cutOff
	shell(t, "sudo iptables --table raw --insert "+rule)
	m.unblock = func() { _ = exec.Command("bash", "-c", "sudo iptables --table raw --delete "+rule).Run() }
	t.Cleanup(func() {
		if t.Failed() {
			m.unblock()
		}
	})
	m.cut = time.Now()
	for m.held = 0; m.held < 8; m.held++ {
		shell(t, fmt.Sprintf("logger --priority user.err --tag demo-app '%s %d'", heldWord, m.held))
		time.Sleep(18 * time.Second)
	}
}

// nothingLost 换过来之后：原来攒着的都到了，一条不少、不重
func (m *outsideMachine) nothingLost(t *testing.T) {
	t.Helper()
	// 旧的正连不上主控：停的时候先不采了，再等手里的两个请求（指标、日志）各自超时，最多各四十秒
	m.complete(t, m.cut, m.started, 95)
	eventually(t, 3*time.Minute, func() error {
		if page := m.machineLogs(t, map[string]any{"query": heldWord, "source": "journal", "limit": 100}); page.Total != int64(m.held) {
			return fmt.Errorf("写了 %d 条，到了 %d 条：%s", m.held, page.Total, asJSON(page.MachineLogs))
		}
		return nil
	})
}

// onlyNew 装好之后只有现在的这一个：早先的服务与程序没有了
func (m *outsideMachine) onlyNew(t *testing.T) {
	t.Helper()
	if one := m.detail(t).Machine; one.OfficialPrograms || !one.FollowsChanges || one.Outdated || one.Switching {
		t.Errorf("装好之后：%s", asJSON(one))
	}
	if units := shell(t, "ls /etc/systemd/system | grep atlhyper-machine"); units != agentUnit+"\natlhyper-machine-disks.service\natlhyper-machine-disks.timer\natlhyper-machine-update.path\natlhyper-machine-update.service" {
		t.Errorf("服务要只剩一个，加上平时不跑的：读盘的、换程序的：%s", units)
	}
	if programs := shell(t, "ls /opt/atlhyper-machine/bin"); programs != "atlhyper-agent" {
		t.Errorf("程序要只剩一个：%s", programs)
	}
}

// dockerRestart 只停 docker.service：docker.socket 还开着，有人连它就会把 Docker 叫起来
func (m *outsideMachine) dockerRestart(t *testing.T) {
	began := time.Now()
	shell(t, "sudo systemctl stop docker.service 2>/dev/null")
	eventually(t, 2*time.Minute, func() error {
		if one := m.detail(t).Machine; !strings.Contains(asJSON(one.Reads), `"docker","path":"","state":"missing"`) {
			return fmt.Errorf("还说看得到 Docker：%s", asJSON(one.Reads))
		}
		return nil
	})
	time.Sleep(45 * time.Second)
	if state, _ := exec.Command("systemctl", "is-active", "docker.service").Output(); strings.TrimSpace(string(state)) != "inactive" {
		t.Errorf("停掉的 Docker 成了 %s", state)
	}
	shell(t, "sudo systemctl start docker.service && docker start $(docker ps --all --quiet --filter label=atlhyper-demo --filter name=demo-front --filter name=demo-db-1)")
	eventually(t, 4*time.Minute, func() error {
		if c := m.container(t, "demo-db-1"); c == nil || c.State != "running" {
			return fmt.Errorf("demo-db-1 %s", asJSON(c))
		}
		return nil
	})
	m.complete(t, began, time.Now().Add(-20*time.Second), 20)
}
