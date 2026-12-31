//go:build realcluster

package realcluster

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// closed Agent 起来时说自己关好了的那一句（atlhyper_agent/sight）
const closed = "只看得到该看的目录，别处的文件读不到"

// kernelCloses 这台测试机的内核有没有「只看得到该看的目录」这一层。集群的节点是上面的容器，用的是同一个内核
func kernelCloses(t *testing.T) bool {
	t.Helper()
	lsm, err := os.ReadFile("/sys/kernel/security/lsm")
	t.Logf("内核打开着的：%s（%v）", lsm, err)
	return strings.Contains(string(lsm), "landlock")
}

// sees 核对 can-read 说的；文件自己的权限都让读，读不到的只能是这一层拦下的
func sees(t *testing.T, said string, readable, hidden []string) {
	t.Helper()
	lines := strings.Split(said, "\n")
	for _, path := range readable {
		if !slices.Contains(lines, "yes "+path) {
			t.Errorf("应当读得到 %s：\n%s", path, said)
		}
	}
	for _, path := range hidden {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, "no "+path+": ") }) {
			t.Errorf("不该读得到 %s：\n%s", path, said)
		}
	}
}

// agentOnlySees 集群里的 Agent：容器的 seccomp 放行，关上了；节点上谁都读得了的文件它也读不到
func agentOnlySees(t *testing.T) {
	t.Helper()
	if !kernelCloses(t) {
		return
	}
	if said := kubectl(t, "logs", "--namespace", "atlhyper", "daemonset/atlhyper-agent", "--container", "agent"); !strings.Contains(said, closed) {
		t.Error("集群里的 Agent 没有关上")
	}
	sees(t, kubectl(t, "exec", "--namespace", "atlhyper", "daemonset/atlhyper-agent", "--container", "agent", "--", "/app/atlhyper-agent", "can-read",
		"/host/proc/stat", "/host/sys/class/net", "/host/root/etc/passwd", "/host/root"),
		[]string{"/host/proc/stat", "/host/sys/class/net"}, []string{"/host/root/etc/passwd", "/host/root"})
}

// onlySees 外面的机器上：正跑着的那个关上了；用 root、照它的设置关一次，不该看的连 root 也读不到
func (m *outsideMachine) onlySees(t *testing.T) {
	if !kernelCloses(t) {
		return
	}
	pid := shell(t, "systemctl show --property=MainPID --value "+agentUnit)
	if said := shell(t, "sudo journalctl --no-pager --output=cat _PID="+pid); !strings.Contains(said, closed) {
		t.Errorf("外面的机器上的 Agent 没有关上：\n%s", said)
	}
	said := shell(t, `sudo bash -c 'set -a; . /etc/atlhyper-machine/connection.env; . /etc/atlhyper-machine/agent.env; exec /opt/atlhyper-machine/bin/atlhyper-agent machine can-read \
		/proc/stat /sys/class/net /opt/atlhyper-machine /etc/passwd /etc/shadow /etc/atlhyper-machine/connection.env /root /'`)
	sees(t, said, []string{"/proc/stat", "/sys/class/net", "/opt/atlhyper-machine"}, []string{"/etc/passwd", "/etc/shadow", "/etc/atlhyper-machine/connection.env", "/root", "/"})
}
