//go:build realcluster

package realcluster

import (
	"bytes"
	"encoding/json"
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

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

// 外面的机器：把流水线这一台自己当成不在集群里的机器，照页面给的命令装。
// 它同时又是这个 k3s 的节点，所以也看得出两边有没有混在一起、装在一台上时端口撞不撞
const (
	outside   = "outside-1"
	agentUnit = "atlhyper-machine-agent.service"
)

// TestOutsideMachine 全部跑一遍要四十多分钟，多半在等真的时间过去，流水线上分几份同时跑（-entry machine-1、machine-2…），每份各起一个集群；
// -entry machine 从头到尾跑一遍，给 -run 挑着跑用。
// 下面的表是唯一一处：先后、哪一步在哪几份里、要靠前面哪几步。没有漏掉的、要靠的都在同一份里，由 machine_parts_test.go 核对
func TestOutsideMachine(t *testing.T) {
	part, ok := outsidePart()
	if !ok {
		t.Skip("这一个集群给 TestRealCluster 用")
	}
	c := connect(t, "real-machine")
	m := &outsideMachine{client: c, script: filepath.Join(t.TempDir(), "atlhyper-machine.sh")}
	steps := []struct {
		name  string
		run   func(t *testing.T)
		parts string // 在第几份里，如 "13"
		needs string // 要靠前面哪几步，写方法名
	}{
		{"登记", m.register, "123", ""},
		// 开满十一分钟的容器才当成平时开着的（见 containersRun），早一点起，等的时候别的步骤照样跑
		{"起几个容器，先不看 Docker", m.startContainers, "23", "register"},
		{"机器上本来就有一个别人的 node-exporter 在跑", m.installOthers, "123", ""},
		{"连不上、令牌不对时说清卡在哪，什么都没有留下", m.refused, "1", "register"},
		{"先照早先的装法装上，连不上主控、攒着没送的", m.installOld, "1", "register"},
		{"照页面给的命令装上；早先装过的，几个服务换成一个，攒着的一条不少、不重", m.install, "123", "register"},
		{"指标到了，名字对，没有混进集群的节点", m.arrived, "1", "install"},
		{"低权限，令牌别的用户看不到", m.unprivileged, "1", "install"},
		{"盘的健康：小服务读过一次，读不到的说为什么，序列号没有写下", m.disksRead, "1", "install"},
		{"谁在用：吃 CPU 的脚本、写盘的服务排在前面，参数没有漏；节点上看得到 k3s", m.whoUses, "2", "install"},
		{"系统日志：警告以上的到了，别的不收", m.journalArrives, "3", "install"},
		{"脚本：定时器与 cron 的都认得出来，失败的各说一件，跑成功了就好了", m.scriptsRun, "2", "install"},
		{"断网之后说没有声音，放开之后补传的到了、没有算两遍", m.cutOff, "1", "install"},
		{"主控重启一次，数据不断", m.masterRestart, "1", "install"},
		{"再跑一次命令也行", m.again, "1", "install"},
		{"从网页更新：换成新的一版，指标没断、不重", m.updateFromWeb, "1", "install"},
		{"从网页更新：起不来的一版自动换回来，说得出为什么", m.updateThatFails, "1", "updateFromWeb"},
		{"再跑一次的命令：安装脚本改过的、冒充的、更旧的都不跑，什么都没有变", m.refusesOtherScripts, "1", "updateThatFails"},
		{"没有签名的、改过的、更旧的都不换；没有特权的那个用户自己也换不了程序", m.refusesOthers, "1", "updateThatFails"},
		{"安装时可以关掉从网页更新，也可以再打开", m.updatesOff, "1", "refusesOthers"},
		{"改了收什么，不跑命令就照新的来；要多给权限的说得出来，再跑一次命令就有了", m.collectMore, "3", "install"},
		{"只看得到该看的目录：别处的文件连 root 照它的设置也读不到", m.onlySees, "13", "install"},
		{"应用：容器里、裸机上各跑一个，互相调用，也调集群里同名的那个", m.startApps, "3", "collectMore"},
		{"三种日志都到了，机器对，没有混进集群的日志", m.logsArrive, "3", "startContainers journalArrives collectMore"},
		{"应用：服务、错误、依赖图对得上，写着在哪台机器上；冒充不了集群里的", m.appsArrive, "3", "installOthers startApps"},
		{"容器：在跑的看得到，停下来的几个各是哪一种", m.containersRun, "3", "startContainers collectMore"},
		{"没按时跑的说得出来，又跑了就好了，没有说错的", m.scriptLate, "2", "scriptsRun"},
		{"平时开着的容器停了说得出来，别的不说；又起来了就好了", m.containerStopped, "3", "containersRun"},
		{"停掉 Docker 不会被叫起来，机器自己的指标不断；起来以后又看得到容器", m.dockerRestart, "3", "startContainers startApps"},
		{"吊销之后送不进来", m.revoked, "3", "startApps"},
		{"拿掉之后什么都不剩", m.removed, "2", "startContainers installOthers scriptsRun"},
	}
	ran := 0
	for _, step := range steps {
		if !strings.Contains(step.parts, part) { // 没有分份的 part 是空的，每一步都算
			continue
		}
		ran++
		if !t.Run(step.name, step.run) {
			return
		}
	}
	if ran == 0 {
		t.Fatalf("没有第 %s 份", part)
	}
	t.Run("AtlHyper 自己没有重启，用了多少内存", func(t *testing.T) {
		t.Logf("\n%s", kubectl(t, "top", "pod", "--namespace", "atlhyper", "--containers"))
	})
}

// memory 一个服务现在用了多少
func memory(t *testing.T, unit string) string {
	t.Helper()
	return shell(t, `printf '%d MB 内存（其中文件缓存以外的 %d MB，最多时 %d MB）' $(($(systemctl show --property=MemoryCurrent --value `+unit+`) / 1048576)) $(($(awk '/^(anon|kernel) /{s+=$2} END{print s}' /sys/fs/cgroup/system.slice/`+unit+`/memory.stat) / 1048576)) $(($(cat /sys/fs/cgroup/system.slice/`+unit+`/memory.peak) / 1048576))`)
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

type outsideMachine struct {
	*client
	script, id, token string
	started           time.Time // 装好、第一批到了的时刻
	bare              *exec.Cmd // 直接跑在机器上的那个应用
	others            string    // 别人的 node-exporter 一开始的样子
	cut               time.Time // 早先的装法从什么时候起送不出去
	held              int       // 那时候起写了几条系统日志
	unblock           func()    // 只有先照早先的装法装过的才有
	kept              string    // 一开始装着的那一版程序与它的发布说明
}

func (m *outsideMachine) list() (model.MachineList, error) {
	var out model.MachineList
	err := m.get("/api/v2/machines", &out)
	return out, err
}

func (m *outsideMachine) detail(t *testing.T) model.MachineDetail {
	t.Helper()
	var out model.MachineDetail
	if err := m.get("/api/v2/machines/"+m.id, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// addMachine 登记一台；先只多收系统日志，Docker 与文件后面改收什么时再加
func (m *outsideMachine) addMachine(name string, out any) error {
	return m.post("/api/v2/machines", model.MachineAddInput{ClusterID: m.cluster, Name: name, Collect: model.MachineCollect{Logs: "warning", Files: []string{}}}, out)
}

func (m *outsideMachine) register(t *testing.T) {
	node := kubectl(t, "get", "node", "--output", "jsonpath={.items[0].metadata.name}")
	eventually(t, 5*time.Minute, func() error {
		list, err := m.list()
		if err == nil && list.Intake != model.MachineIntakeReady {
			err = fmt.Errorf("Station 还没有来取：%s", list.Intake)
		}
		if err != nil {
			return err
		}
		var pods json.RawMessage // 快照比开始取晚一点到；没到之前认不出与节点重名
		if err := m.get("/api/v2/pods", &pods); err != nil || !strings.Contains(string(pods), `"`+node+`"`) {
			return fmt.Errorf("集群的快照还没有到：%v", err)
		}
		return nil
	})
	var issued model.MachineIssued
	if err := m.addMachine(outside, &issued); err != nil {
		t.Fatal(err)
	}
	m.id, m.token = issued.Machine.ID, issued.Token
	for _, taken := range []string{outside, node} {
		if err := m.addMachine(taken, nil); err == nil || !strings.Contains(err.Error(), "409") {
			t.Errorf("名字 %s 已经有了：%v", taken, err)
		}
	}
}

// run 照页面给的命令：先下载脚本，再用 sudo 跑
func (m *outsideMachine) run(to, token string) (string, error) {
	command := fmt.Sprintf("curl -fsSLo %[1]s %[2]s/machines/install.sh && sudo sh %[1]s --to %[3]s --token %[4]s", m.script, m.master, to, token)
	out, err := exec.Command("bash", "-c", command).CombinedOutput()
	return strings.ReplaceAll(string(out), token, "<token>"), err
}

func (m *outsideMachine) refused(t *testing.T) {
	wrong := "atlm_" + strings.Repeat("A", 43)
	for name, tc := range map[string]struct{ to, token, says string }{
		"令牌不对":   {m.master, wrong, "the token is not accepted"},
		"名字解析不了": {"http://atlhyper.invalid", m.token, "cannot be resolved"},
		"连不上":    {"http://127.0.0.1:9", m.token, "cannot be reached"},
		"不是它":    {"http://" + kubectl(t, "get", "service", "kube-dns", "--namespace", "kube-system", "--output", "jsonpath={.spec.clusterIP}") + ":9153", m.token, "does not take in machines"},
		"不像地址":   {"atlhyper.example.com", m.token, "is not an address"},
		"不像令牌":   {m.master, "secret", "not a token of a machine"},
	} {
		out, err := m.run(tc.to, tc.token)
		if err == nil || !strings.Contains(out, "Not installed: ") || !strings.Contains(out, tc.says) {
			t.Errorf("%s：%v\n%s", name, err, out)
		}
	}
	leftovers(t)
}

// leftovers 这台机器上不能有它的东西（下载下来的脚本除外）
func leftovers(t *testing.T) {
	t.Helper()
	out, err := exec.Command("sudo", "find", "/etc", "/opt", "/var/lib", "/usr/local", "/run/systemd", "-name", "*atlhyper-machine*", "-o", "-name", "atlhyper-run*").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("还留着：\n%s", out)
	}
	if out, _ := exec.Command("systemctl", "list-units", "--all", "--no-legend", "atlhyper-machine-*").Output(); len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("服务还在：%s", out)
	}
	if out, _ := exec.Command("getent", "passwd", "atlhyper-machine").Output(); len(out) > 0 {
		t.Errorf("用户还在：%s", out)
	}
}

func (m *outsideMachine) install(t *testing.T) {
	began := time.Now()
	out, err := m.run(m.master, m.token)
	t.Logf("用了 %s\n%s", time.Since(began).Round(time.Second), out)
	if err != nil {
		t.Fatal(err)
	}
	m.started = time.Now()
	if !strings.Contains(out, `"`+outside+`" is sending its metrics`) || !strings.Contains(out, "is not encrypted") || !strings.Contains(out, "Collecting the system log, warnings and above.") {
		t.Error("没有说成了、没有提醒没有加密，或没有说收不收得到系统日志")
	}
	if m.unblock != nil { // 这一份里先照早先的装法装过
		m.unblock()
		m.nothingLost(t)
	}
	m.onlyNew(t)
}

func (m *outsideMachine) arrived(t *testing.T) {
	eventually(t, 5*time.Minute, func() error {
		list, err := m.list()
		if err != nil {
			return err
		}
		if len(list.Machines) != 1 || list.Silent != 0 {
			return fmt.Errorf("列出来 %+v", list)
		}
		one := list.Machines[0]
		if one.Name != outside || one.State != model.MachineOK || !strings.HasPrefix(one.OS, "Ubuntu ") || one.CPUCores != runtime.NumCPU() || one.CPUPct == nil || one.MemoryPct == nil ||
			*one.MemoryPct <= 0 || one.DiskPct == nil || *one.DiskPct <= 0 {
			return fmt.Errorf("这一行 %s", asJSON(one))
		}
		return nil
	})
	var machines model.MachineRows
	var summary struct {
		Data model.InfraSummary `json:"data"`
	}
	if err := m.get("/api/v2/observe/machines", &machines); err != nil {
		t.Fatal(err)
	}
	inside := slices.DeleteFunc(slices.Clone(machines.Rows), func(r model.MachineRow) bool { return r.Outside })
	if len(inside) != 1 || inside[0].Name == outside || !slices.ContainsFunc(machines.Rows, func(r model.MachineRow) bool { return r.Outside && r.Name == outside }) {
		t.Errorf("集群里的节点与外面的机器 %+v", machines.Rows)
	}
	if err := m.get("/api/v2/observe/metrics/summary", &summary); err != nil {
		t.Fatal(err)
	}
	if total := summary.Data.TotalNodes; total == nil || *total != 1 || summary.Data.Capacity.CPUCores != float64(runtime.NumCPU()) {
		t.Errorf("集群的合计把外面的机器算进去了：%+v", summary.Data)
	}
	eventually(t, 3*time.Minute, func() error {
		var history struct {
			Data map[string][]struct{ Value float64 } `json:"data"`
		}
		if err := m.get("/api/v2/machines/"+m.id+"/history", &history, "hours", "1"); err != nil {
			return err
		}
		if len(history.Data["cpu"]) < 2 || len(history.Data["memory"]) < 2 || len(history.Data["disk"]) < 2 {
			return fmt.Errorf("曲线 %+v", history.Data)
		}
		return nil
	})
	node := m.detail(t).Node
	if node == nil || node.Kernel == "" || len(node.Disks) == 0 {
		t.Errorf("详情 %+v", node)
	}
}

func shell(t *testing.T, command string) string {
	t.Helper()
	out, err := exec.Command("bash", "-c", command).CombinedOutput()
	if err != nil {
		t.Fatalf("%s：%v\n%s", command, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (m *outsideMachine) unprivileged(t *testing.T) {
	for _, unit := range []string{agentUnit} {
		pid := shell(t, "systemctl show --property=MainPID --value "+unit)
		if uid := shell(t, "stat --format=%u /proc/"+pid); uid == "0" || uid == strconv.Itoa(os.Getuid()) {
			t.Errorf("%s 用的是用户 %s", unit, uid)
		}
		if capabilities := shell(t, "grep CapEff /proc/"+pid+"/status"); !strings.HasSuffix(capabilities, "0000000000000000") {
			t.Errorf("%s 还有特权：%s", unit, capabilities)
		}
		t.Logf("%s 用了 %s", unit, memory(t, unit))
	}
	t.Logf("磁盘：\n%s", shell(t, "sudo du -sh /opt/atlhyper-machine /etc/atlhyper-machine /var/lib/private/atlhyper-machine"))
	if mode := shell(t, "stat --format='%a %U' /etc/atlhyper-machine/connection.env"); mode != "600 root" {
		t.Errorf("写着令牌的文件是 %s", mode)
	}
	if writable := shell(t, "sudo find /opt/atlhyper-machine /etc/atlhyper-machine /etc/systemd/system/atlhyper-machine-*.service -perm /022"); writable != "" {
		t.Errorf("别的用户改得了：\n%s", writable)
	}
	t.Logf("放程序的上一层目录带不带默认 ACL：\n%s", shell(t, "getfacl --absolute-names /opt || true"))
	for _, where := range []string{"systemctl show " + agentUnit, "sudo journalctl --no-pager --unit='atlhyper-machine-*'", "cat /etc/atlhyper-machine/agent.env /etc/systemd/system/atlhyper-machine-*", "ps -eo args"} {
		if strings.Contains(shell(t, where), m.token) {
			t.Errorf("%s 里看得到令牌", where)
		}
	}
	// 按进程号认：这台测试机同时是集群的节点，上面还有一个集群里的 Agent，程序名一样，它听着自己的几个口
	pid := shell(t, "systemctl show --property=MainPID --value "+agentUnit)
	all := shell(t, "sudo ss --listening --tcp --numeric --processes")
	if !strings.Contains(all, "pid=") {
		t.Fatalf("看不出各个口是谁听着的：\n%s", all)
	}
	for line := range strings.Lines(all) {
		if strings.Contains(line, "pid="+pid+",") {
			t.Errorf("没有选收应用的，不该听着：%s", line)
		}
	}
}

// stored 库里从 from 起、到 to 止有几行、几个不同的时刻，相邻两个最多隔几秒
func (m *outsideMachine) stored(t *testing.T, from, to time.Time) (rows, moments, gap int) {
	t.Helper()
	query := fmt.Sprintf(`SELECT count(), uniqExact(TimeUnix), max(gap) FROM (SELECT TimeUnix, dateDiff('second', lagInFrame(TimeUnix, 1, TimeUnix) OVER (ORDER BY TimeUnix), TimeUnix) AS gap
		FROM atlhyper.otel_metrics_gauge WHERE MetricName = 'node_load1' AND ResourceAttributes['net.host.name'] = 'machine/%s' AND TimeUnix BETWEEN fromUnixTimestamp(%d) AND fromUnixTimestamp(%d))`, outside, from.Unix(), to.Unix())
	pod := kubectl(t, "get", "pod", "--namespace", "atlhyper", "--selector", "app.kubernetes.io/component=station", "--output", "jsonpath={.items[0].metadata.name}")
	out := kubectl(t, "exec", "--namespace", "atlhyper", pod, "--container", "clickhouse", "--", "clickhouse-client", "--query", query)
	if _, err := fmt.Sscan(out, &rows, &moments, &gap); err != nil {
		t.Fatalf("%q：%v", out, err)
	}
	return rows, moments, gap
}

// complete 这一段里每 15 秒一份，一份不少、一份不多
func (m *outsideMachine) complete(t *testing.T, from, to time.Time, allowedGap int) {
	t.Helper()
	eventually(t, 5*time.Minute, func() error {
		rows, moments, gap := m.stored(t, from, to)
		if want := int(to.Sub(from).Seconds()) / 15; rows != moments || moments < want-3 || gap > allowedGap {
			return fmt.Errorf("库里 %d 行、%d 个时刻，应有约 %d 个；最多隔 %d 秒", rows, moments, want, gap)
		}
		return nil
	})
}

func (m *outsideMachine) cutOff(t *testing.T) {
	owner := func() string { return shell(t, "systemctl show --property=UID --value "+agentUnit) }
	uid := owner()
	// 放在 raw 表里：filter 表的 OUTPUT 由 k3s 的网络策略隔一阵就重排一次，它放行的排到这一条前面去
	rule := "OUTPUT --protocol tcp --dport 8080 --match owner --uid-owner " + uid + " --jump DROP"
	shell(t, "sudo iptables --table raw --insert "+rule)
	unblock := func() { _ = exec.Command("bash", "-c", "sudo iptables --table raw --delete "+rule).Run() }
	defer unblock()
	cut := time.Now()
	eventually(t, 8*time.Minute, func() error {
		list, err := m.list()
		if err == nil && (list.Machines[0].State != model.MachineSilent || list.Silent != 1) {
			err = fmt.Errorf("现在 %s", asJSON(list.Machines[0]))
		}
		return err
	})
	if quiet := time.Since(cut); quiet < 5*time.Minute-20*time.Second {
		t.Errorf("才 %s 就说没有声音", quiet)
	}
	if one := m.detail(t).Machine; one.DiskPct == nil || one.CPUPct != nil {
		t.Errorf("没有声音时磁盘要写最后一次的，CPU 不写：%s", asJSON(one))
	}
	t.Logf("挡掉的：\n%s", shell(t, "sudo iptables --table raw --list OUTPUT --verbose --numeric"))
	m.told(t, func(i incident) bool {
		return i.State == string(aiops.StateWarning) || i.State == string(aiops.StateIncident)
	})
	shell(t, "sudo systemctl restart "+agentUnit) // 存着没送的不能丢
	if now := owner(); now != uid {
		t.Fatalf("重启之后换了用户（%s → %s），挡不住了", uid, now)
	}
	time.Sleep(30 * time.Second)
	unblock()
	back := time.Now()
	eventually(t, 3*time.Minute, func() error {
		list, err := m.list()
		if err == nil && list.Machines[0].State != model.MachineOK {
			err = fmt.Errorf("现在 %s", asJSON(list.Machines[0]))
		}
		return err
	})
	silences := m.detail(t).Silences
	if len(silences) != 1 || silences[0].EndedAt == nil || silences[0].Seconds < int64(back.Sub(cut).Seconds())-30 || silences[0].Seconds > int64(back.Sub(cut).Seconds())+90 {
		t.Errorf("断了 %s，记下的 %s", back.Sub(cut), asJSON(silences))
	}
	m.told(t, func(i incident) bool {
		return i.State == string(aiops.StateRecovery) || i.State == string(aiops.StateStable)
	})
	// 重启它的那一下最多隔这么久：离上一次量最多 15 秒，旧的停下时手里那一批连不上、最多等 40 秒才算完，
	// 新的起来、量第一次再几秒（先照记在盘上的收，不等主控回答）
	m.complete(t, cut, back, 60)
	t.Logf("存着没送的那几分钟补传完之后，用了 %s", memory(t, agentUnit))
}

// told 没有声音开一件事，说的是这一台，别的什么都不报
func (m *outsideMachine) told(t *testing.T, state func(incident) bool) {
	t.Helper()
	eventually(t, 4*time.Minute, func() error {
		list := slices.DeleteFunc(m.incidents(t), func(i incident) bool { // 说脚本的另看，见 scriptLate
			_, kind, _ := aiops.SplitEntityKey(i.Subject)
			return kind == aiops.EntityMachineScript || kind == aiops.EntityMachineContainer
		})
		if len(list) != 1 || list[0].Subject != aiops.MachineEntityKey(outside) || list[0].Severity != string(severity.High) || !state(list[0]) {
			return fmt.Errorf("现在的事件 %+v", list)
		}
		return nil
	})
	// 事件页要的几样：主体不是节点、也不是应用，都要答得出来
	for _, i := range m.incidents(t) {
		for _, part := range []string{"", "/chain", "/investigation", "/postmortem"} {
			var got json.RawMessage
			if err := m.get("/api/v2/aiops/incidents/"+i.ID+part, &got); err != nil {
				t.Errorf("事件 %s%s：%v", i.Subject, part, err)
			} else if part != "/postmortem" {
				t.Logf("事件 %s%s：%.1500s", i.Subject, part, got)
			}
		}
	}
}

func (m *outsideMachine) masterRestart(t *testing.T) {
	began := time.Now()
	kubectl(t, "rollout", "restart", "deployment", "atlhyper-controller", "--namespace", "atlhyper")
	kubectl(t, "rollout", "status", "deployment", "atlhyper-controller", "--namespace", "atlhyper", "--timeout=180s")
	time.Sleep(time.Minute)
	m.complete(t, began.Add(-time.Minute), time.Now().Add(-20*time.Second), 20)
	eventually(t, 3*time.Minute, func() error {
		list, err := m.list()
		if err == nil && list.Machines[0].State != model.MachineOK {
			err = fmt.Errorf("现在 %s", asJSON(list.Machines[0]))
		}
		return err
	})
}

func (m *outsideMachine) again(t *testing.T) {
	var issued model.MachineIssued
	if err := m.post("/api/v2/machines/"+m.id+"/token", struct{}{}, &issued); err != nil {
		t.Fatal(err)
	}
	if out, err := m.run(m.master, m.token); err == nil || !strings.Contains(out, "the token is not accepted") {
		t.Errorf("换掉的令牌：%v\n%s", err, out)
	}
	m.token = issued.Token
	began := time.Now()
	out, err := m.run(m.master, m.token)
	t.Logf("用了 %s\n%s", time.Since(began).Round(time.Second), out)
	if err != nil || strings.Contains(out, "Downloading") {
		t.Errorf("再跑一次：%v", err)
	}
}

func (m *outsideMachine) revoked(t *testing.T) {
	if err := m.call(http.MethodDelete, "/api/v2/machines/"+m.id, nil, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Second) // 已经收下的写完
	from := time.Now()
	m.sendToApps(t) // 吊销的只是机器的令牌，应用之间照样通：都要回得对，不然「没有进来」说明不了什么
	time.Sleep(45 * time.Second)
	if rows, _, _ := m.stored(t, from.Add(-5*time.Second), time.Now()); rows != 0 {
		t.Errorf("吊销之后又进了 %d 行", rows)
	}
	if rows := m.count(t, "otel_traces", fmt.Sprintf("startsWith(ResourceAttributes['service.namespace'], '_outside') AND Timestamp >= fromUnixTimestamp(%d)", from.Unix())); rows != 0 {
		t.Errorf("吊销之后应用的链路又进了 %d 段", rows)
	}
	if list, err := m.list(); err != nil || len(list.Machines) != 0 {
		t.Errorf("还列着 %+v %v", list, err)
	}
}

func (m *outsideMachine) removed(t *testing.T) {
	if m.bare != nil {
		_ = m.bare.Process.Kill()
		_ = m.bare.Wait()
	}
	defer shell(t, "sudo systemctl disable --quiet --now "+othersExporter+"; sudo rm -rf /etc/systemd/system/"+othersExporter+" /usr/local/bin/node_exporter /var/lib/node_exporter")
	defer m.othersUntouched(t)
	defer shell(t, "docker rm --force $(docker ps --all --quiet --filter label=atlhyper-demo) >/dev/null; sudo rm -rf "+demoLogs)
	said := shell(t, "sudo sh "+m.script+" --remove")
	t.Log(said)
	m.scriptsLeft(t, said)
	t.Log(shell(t, "sudo sh "+m.script+" --remove"))
	leftovers(t)
	if out := shell(t, "sudo sh "+m.script+" --remove"); !strings.Contains(out, "Nothing of it is installed") {
		t.Errorf("再拿掉一次：%s", out)
	}
}
