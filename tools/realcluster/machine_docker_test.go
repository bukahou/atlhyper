//go:build realcluster

package realcluster

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
)

const (
	demoLogs  = "/var/log/atlhyper-demo"
	demoImage = "example.test/shop:ci"
	// 三种日志各写一句，正文里都有这个词，别处没有
	demoWord = "atlhyper-demo-line"
)

// demoContainer 起一个容器；project 不为空的写成 compose 起的那样
func demoContainer(t *testing.T, name, project string, options ...string) {
	t.Helper()
	labels := "--label atlhyper-demo=1"
	if project != "" {
		labels += " --label com.docker.compose.project=" + project + " --label com.docker.compose.oneoff=False"
	}
	shell(t, fmt.Sprintf("docker run --detach --name %s %s %s %s", name, labels, strings.Join(options, " "), demoImage))
}

func (m *outsideMachine) startContainers(t *testing.T) {
	serving := "--env LOAD_LISTEN=:8080 --env LOG_LINE='level=error msg=\"" + demoWord + " container\"'"
	demoContainer(t, "demo-web-1", "demo", serving)
	demoContainer(t, "demo-db-1", "demo", "--env LOAD_LISTEN=:8080")
	if got := m.detail(t); got.Machine.Docker != model.MachineDockerOff || len(got.Containers) != 0 {
		t.Errorf("没有选要看 Docker：%s", asJSON(got.Machine))
	}
}

func (m *outsideMachine) machineLogs(t *testing.T, query map[string]any) (page struct {
	command.MachineLogs
	Window struct{ From, To time.Time } `json:"window"`
}) {
	t.Helper()
	if query["since"] == nil {
		query["since"] = "1h"
	}
	if err := m.post("/api/v2/machines/"+m.id+"/logs/query", query, &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func (m *outsideMachine) journalArrives(t *testing.T) {
	shell(t, "logger --priority user.info --tag demo-app '"+demoWord+" info' && logger --priority user.err --tag demo-app '"+demoWord+" journal'")
	eventually(t, 3*time.Minute, func() error {
		if page := m.machineLogs(t, map[string]any{"query": demoWord, "source": "journal"}); page.Total != 1 || page.Logs[0].Body != demoWord+" journal" || page.Logs[0].Level != "error" || page.Logs[0].Identifier != "demo-app" {
			return fmt.Errorf("%s", asJSON(page.MachineLogs))
		}
		return nil
	})
}

// notNamed 写进还没有点名的文件里的
const notNamed = "demo-password-before"

func (m *outsideMachine) collectMore(t *testing.T) {
	shell(t, "sudo install --directory --mode=755 "+demoLogs)
	for file, mode := range map[string]string{"open.log": "644 root:root", "group.log": "640 root:adm", "secret.log": "600 root:root"} {
		bits, owner, _ := strings.Cut(mode, " ")
		shell(t, fmt.Sprintf("sudo touch %[1]s/%[2]s && sudo chmod %[3]s %[1]s/%[2]s && sudo chown %[4]s %[1]s/%[2]s", demoLogs, file, bits, owner))
	}
	files := []string{demoLogs + "/open.log", demoLogs + "/group.log", demoLogs + "/secret.log", demoLogs + "/later/*.log"}
	change, _ := json.Marshal(model.MachineUpdateInput{Collect: &model.MachineCollect{Logs: "all", Docker: true, Files: files, Apps: true}})
	if err := m.call(http.MethodPut, "/api/v2/machines/"+m.id, change, nil); err != nil {
		t.Fatal(err)
	}
	// 不用多给权限的，它自己换上；要多给的说要再跑一次命令
	reads := func(docker, containerLogs, group, secret string) []model.MachineRead {
		out := []model.MachineRead{{What: "timers", State: "ok"}, {What: "logs", State: "ok"}, {What: "docker", State: model.MachineReadState(docker)}}
		if containerLogs != "" {
			out = append(out, model.MachineRead{What: "container_logs", State: model.MachineReadState(containerLogs)})
		}
		return append(out, model.MachineRead{What: "apps", State: "ok"}, model.MachineRead{What: "file", Path: files[0], State: "ok"}, model.MachineRead{What: "file", Path: files[1], State: model.MachineReadState(group)},
			model.MachineRead{What: "file", Path: files[2], State: model.MachineReadState(secret)}, model.MachineRead{What: "file", Path: files[3], State: "missing"})
	}
	// 装的时候没有点名的文件一个都不读：谁都读得了的也不读，不说有没有
	notAllowed := reads("denied", "", "not_allowed", "not_allowed")
	for i := range notAllowed {
		if notAllowed[i].What == "file" {
			notAllowed[i].State = "not_allowed"
		}
	}
	eventually(t, 3*time.Minute, func() error {
		if one := m.detail(t).Machine; one.Switching || !one.Outdated || !slices.Equal(one.Reads, notAllowed) {
			return fmt.Errorf("还没有自己换上：%s", asJSON(one))
		}
		return nil
	})
	for _, file := range []string{"open", "secret"} {
		shell(t, fmt.Sprintf("echo '%s=%s' | sudo tee --append %s/%s.log >/dev/null", notNamed, file, demoLogs, file))
	}
	time.Sleep(2 * time.Minute)
	if page := m.machineLogs(t, map[string]any{"query": notNamed}); page.Total != 0 || !m.detail(t).Machine.Outdated {
		t.Fatalf("没有在机器上点过名就读了：%s", asJSON(page.MachineLogs))
	}
	began := time.Now()
	out, err := exec.Command("bash", "-c", fmt.Sprintf("curl -fsSLo %[1]s %[2]s/machines/install.sh && sudo sh %[1]s --update", m.script, m.master)).CombinedOutput()
	t.Logf("再跑一次命令用了 %s\n%s", time.Since(began).Round(time.Second), out)
	if err != nil {
		t.Fatal(err)
	}
	if list := shell(t, "stat --format='%a %U' /etc/atlhyper-machine/files"); list != "644 root" {
		t.Errorf("名单谁改得了：%s", list)
	}
	for _, said := range []string{"These log files may be read from now on, and no others.", "\n  " + files[2] + "\n", "Collecting the containers of Docker.", "Collecting " + files[0], "Collecting " + files[1], "Collecting " + files[2], "No such file yet: " + files[3]} {
		if !strings.Contains(string(out), said) {
			t.Errorf("没有说 %q", said)
		}
	}
	one := m.detail(t).Machine
	if one.Outdated || !slices.Equal(one.Reads, reads("ok", "ok", "ok", "ok")) { // 选了 Docker 的什么文件都读得了
		t.Errorf("装完报回来的 %s", asJSON(one))
	}

	// 选了 Docker 的：不是 root，只多一样「读得到任何文件」；令牌别的用户照样读不到
	pid := shell(t, "systemctl show --property=MainPID --value "+agentUnit)
	if uid := shell(t, "stat --format=%u /proc/"+pid); uid == "0" {
		t.Error("用了 root")
	}
	if capabilities := shell(t, "grep CapEff /proc/"+pid+"/status"); !strings.HasSuffix(capabilities, "0000000000000004") {
		t.Errorf("特权：%s", capabilities)
	}
	for _, unit := range []string{agentUnit} {
		environ := "/proc/" + shell(t, "systemctl show --property=MainPID --value "+unit) + "/environ"
		if out, err := exec.Command("sudo", "-u", "nobody", "cat", environ).CombinedOutput(); err == nil {
			t.Errorf("别的用户读得到 %s 的环境变量（%d 字节）", unit, len(out))
		}
	}
	if out, err := exec.Command("sudo", "-u", "nobody", "cat", "/etc/atlhyper-machine/connection.env").CombinedOutput(); err == nil {
		t.Errorf("别的用户读得到令牌那份文件（%d 字节）", len(out))
	}
}

func (m *outsideMachine) logsArrive(t *testing.T) {
	shell(t, "logger --priority user.info --tag demo-app '"+demoWord+" second'")
	for _, file := range []string{"open", "group", "secret"} {
		shell(t, fmt.Sprintf("echo '%s %s' | sudo tee --append %s/%s.log >/dev/null", demoWord, file, demoLogs, file))
	}
	// 点了名的目录里，有人放了一个指到别处的：这个服务什么文件都读得了，也不读它
	shell(t, fmt.Sprintf("sudo mkdir -p %[1]s/later && echo '%[2]s stolen' | sudo tee /root/demo-password >/dev/null && sudo ln -s /root/demo-password %[1]s/later/link.log && echo '%[2]s later' | sudo tee %[1]s/later/real.log >/dev/null", demoLogs, demoWord))
	defer shell(t, "sudo rm -f /root/demo-password")
	eventually(t, 4*time.Minute, func() error {
		var got []string
		for _, e := range m.machineLogs(t, map[string]any{"query": demoWord, "limit": 100}).Logs {
			if line := strings.Join([]string{e.Source, e.Origin, e.Level, e.Body}, " "); !slices.Contains(got, line) {
				got = append(got, line)
			}
		}
		slices.Sort(got)
		want := []string{"container demo-web-1 error level=error msg=\"" + demoWord + " container\"",
			"file " + demoLogs + "/group.log other " + demoWord + " group", "file " + demoLogs + "/later/real.log other " + demoWord + " later", "file " + demoLogs + "/open.log other " + demoWord + " open", "file " + demoLogs + "/secret.log other " + demoWord + " secret"}
		journal := slices.DeleteFunc(slices.Clone(got), func(line string) bool { return !strings.HasPrefix(line, "journal ") })
		others := slices.DeleteFunc(slices.Clone(got), func(line string) bool { return strings.HasPrefix(line, "journal ") })
		// logger 写完就退，系统日志有时来得及认出它是哪个单元的，有时来不及：从哪来的不核对
		second := slices.ContainsFunc(journal, func(line string) bool { return strings.HasSuffix(line, " info "+demoWord+" second") })
		if !slices.Equal(others, want) || len(journal) != 2 || !second {
			return fmt.Errorf("到了的\n%s", strings.Join(got, "\n"))
		}
		return nil
	})
	if page := m.machineLogs(t, map[string]any{"query": notNamed}); page.Total != 0 {
		t.Errorf("点名之前就在文件里的也送来了：%s", asJSON(page.MachineLogs))
	}
	page := m.machineLogs(t, map[string]any{"level": "error", "source": "container", "origin": "demo-web-1", "limit": 5})
	if page.Total == 0 || len(page.Points) == 0 || !slices.ContainsFunc(page.Origins, func(o machine.LogOrigin) bool { return o.Source == "journal" }) { // 从哪来的不受来源的筛选影响
		t.Errorf("按容器的名字筛：%s", asJSON(page.MachineLogs))
	}
	var cluster struct {
		Data struct {
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := m.post("/api/v2/observe/logs/query", map[string]any{"cluster_id": m.cluster, "query": demoWord, "since": "1h"}, &cluster); err != nil || cluster.Data.Total != 0 {
		t.Errorf("集群的日志里多了 %d 条：%v", cluster.Data.Total, err)
	}
	for _, unit := range []string{agentUnit} {
		t.Logf("%s 用了 %s", unit, memory(t, unit))
	}
	t.Logf("磁盘：\n%s", shell(t, "sudo du -sh /opt/atlhyper-machine /etc/atlhyper-machine /var/lib/private/atlhyper-machine /var/lib/private/atlhyper-machine-docker"))
}

func (m *outsideMachine) container(t *testing.T, name string) *model.MachineContainer {
	t.Helper()
	list := m.detail(t).Containers
	i := slices.IndexFunc(list, func(c model.MachineContainer) bool { return c.Name == name })
	if i < 0 {
		return nil
	}
	return &list[i]
}

func (m *outsideMachine) containersRun(t *testing.T) {
	eventually(t, 4*time.Minute, func() error {
		c := m.container(t, "demo-web-1")
		if c == nil || c.State != model.ContainerRunning || c.Project != "demo" || c.Image != demoImage || c.CPUPct == nil || c.MemoryBytes == nil || *c.MemoryBytes == 0 {
			return fmt.Errorf("demo-web-1 %s", asJSON(c))
		}
		return nil
	})
	// 开满十分钟的才当成平时开着的
	eventually(t, 12*time.Minute, func() error {
		if c := m.container(t, "demo-web-1"); c == nil || c.UptimeSeconds == nil || *c.UptimeSeconds < 11*60 {
			return fmt.Errorf("还没有开满：%s", asJSON(c))
		}
		return nil
	})
	demoContainer(t, "demo-job", "", "--env LOAD_LISTEN=not-an-address")
	demoContainer(t, "demo-short-1", "demo", "--env LOAD_LISTEN=:8080")
	demoContainer(t, "demo-removed", "", "--rm --env LOAD_LISTEN=:8080")
	eventually(t, 4*time.Minute, func() error {
		for _, name := range []string{"demo-short-1", "demo-removed"} {
			if c := m.container(t, name); c == nil || c.State != model.ContainerRunning {
				return fmt.Errorf("%s %s", name, asJSON(c))
			}
		}
		return nil
	})
	shell(t, "docker kill demo-web-1 demo-short-1 demo-removed")
}

func (m *outsideMachine) containerStopped(t *testing.T) {
	stopped := func() map[string]incident {
		out := map[string]incident{}
		for _, i := range m.incidents(t) {
			if _, kind, name := aiops.SplitEntityKey(i.Subject); kind == aiops.EntityMachineContainer {
				out[strings.TrimPrefix(name, outside+"/")] = i
			}
		}
		return out
	}
	eventually(t, 12*time.Minute, func() error {
		if got := stopped(); !ongoing(got["demo-web-1"]) || got["demo-web-1"].Severity != string(severity.Medium) {
			return fmt.Errorf("说容器的事件 %+v，现在 %s", got, asJSON(m.container(t, "demo-web-1")))
		}
		return nil
	})
	if got := stopped(); len(got) != 1 {
		t.Errorf("不该说的也说了：%+v", got)
	}
	if c := m.container(t, "demo-web-1"); c == nil || c.State != model.ContainerStopped || !c.Alerting || c.StoppedAt == nil {
		t.Errorf("停了的 %s", asJSON(c))
	}
	if c := m.container(t, "demo-short-1"); c == nil || c.State != model.ContainerStopped || c.Alerting || c.WhyQuiet != "short" {
		t.Errorf("没开多久就停了的 %s", asJSON(c))
	}
	if c := m.container(t, "demo-removed"); c != nil {
		t.Errorf("停下来就删掉了的还列着 %s", asJSON(c))
	}
	shell(t, "docker start demo-web-1")
	eventually(t, 5*time.Minute, func() error {
		if got := stopped(); ongoing(got["demo-web-1"]) {
			return fmt.Errorf("又起来了之后 %+v", got)
		}
		return nil
	})
}
