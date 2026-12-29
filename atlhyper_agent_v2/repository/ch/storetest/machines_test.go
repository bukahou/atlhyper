//go:build realstore

package storetest

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/atlhyper_agent_v2/service/machineintake"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 两台机器送的数一样，twice 的每一批都送了两遍（回执没送到、Station 又重启过的那种重送）。
// 都自称是集群里的那台节点、那个 Pod，还夹带入口的请求数
const (
	machineOnce  = "backup-01"
	machineTwice = "backup-02"
	forgedLoad   = 987
)

func sendMachines(t *testing.T, now time.Time) {
	t.Helper()
	claims := resourceOf(service)
	for key, value := range map[string]any{"net.host.name": nodeName, "host.name": nodeName, "server.address": nodeName, "service.instance.id": nodeName, "service.name": "node-exporter"} {
		claims[key] = value
	}
	now = now.Truncate(time.Minute) // 曲线按分钟分格：最后一格里只有一次采样，进了两遍的那台有两行
	const steps = 17                // 四分钟，每 15 秒一次
	for i := range steps {
		at, n := now.Add(-time.Duration(steps-1-i)*15*time.Second), float64(i)
		device, disk := map[string]any{"device": "eth0"}, map[string]any{"device": "sda"}
		root := map[string]any{"device": "/dev/sda1", "mountpoint": "/", "fstype": "ext4"}
		list := []object{
			gauge("node_load1", forgedLoad, at, map[string]any{"k8s.node.name": nodeName}), gauge("node_load5", forgedLoad, at, nil),
			gauge(metrics.MetricOSInfo, 1, at, map[string]any{"pretty_name": "Ubuntu 24.04.1 LTS", "name": "Ubuntu"}),
			gauge("node_uname_info", 1, at, map[string]any{"release": "6.8.0-1-generic", "machine": "x86_64", "nodename": nodeName}),
			gauge("node_memory_MemTotal_bytes", 4e9, at, nil), gauge("node_memory_MemAvailable_bytes", 1e9, at, nil),
			gauge("node_filesystem_size_bytes", 1e11, at, root), gauge("node_filesystem_avail_bytes", 4e10, at, root),
			gauge("node_network_up", 1, at, device), gauge("node_boot_time_seconds", float64(now.Add(-time.Hour).Unix()), at, nil),
			sum("node_cpu_seconds_total", 3*n, at, map[string]any{"cpu": "0", "mode": "user"}), sum("node_cpu_seconds_total", 12*n, at, map[string]any{"cpu": "0", "mode": "idle"}),
			sum("node_network_receive_bytes_total", 15000*n, at, device), sum("node_network_carrier_changes_total", 1, at, device),
			sum("node_disk_written_bytes_total", 30000*n, at, disk), sum("node_disk_writes_completed_total", 15*n, at, disk), sum("node_disk_write_time_seconds_total", 0.03*n, at, disk),
			sum("traefik_service_requests_total", 1e6*n, at, map[string]any{"service": "shop-checkout-80@kubernetes", "code": "500"}),
			sum("ingress_requests_total", 1e6*n, at, map[string]any{"service": "shop/checkout", "status": "500"}),
		}
		if i%4 == 0 { // 脚本的一分钟抓一次
			list = append(list, scriptSamples(now, at, i)...)
		}
		body, err := json.Marshal(object{"resourceMetrics": []object{metricsOf(claims, list)}})
		if err != nil {
			t.Fatal(err)
		}
		for name, times := range map[string]int{machineOnce: 1, machineTwice: 2} {
			for range times { // 每次换一个转交的，不认得上一次的：两遍都进了库
				b := agentproto.MachineBatch{ID: "b", MachineID: name, MachineName: name, Signal: agentproto.SignalMetrics, ContentType: "application/json", Body: body}
				if got := machineintake.NewForwarder(machineintake.CollectorAddress).Forward(context.Background(), []agentproto.MachineBatch{b})[0].Outcome; got != agentproto.OutcomeStored {
					t.Fatalf("采集器没有收下 %s 的：%s", name, got)
				}
			}
		}
	}
}

// 冒充不了集群里的节点，也夹带不了别的指标；同一批进了两遍的，查出来的数与进一遍的一样
func checkMachines(t *testing.T, client sdk.ClickHouseClient) {
	ctx := context.Background()
	repo := query.NewMetricsQueryRepository(client, nodes())
	inCluster, err := repo.ListAllNodeMetrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(inCluster) != 1 || inCluster[0].NodeName != nodeName || inCluster[0].CPU.Load1 == forgedLoad || inCluster[0].CPU.Load5 == forgedLoad {
		t.Errorf("集群里的节点 %+v", inCluster)
	}
	var stray uint64
	if err := client.QueryRow(ctx, `SELECT count() FROM otel_metrics_sum WHERE MetricName IN ('traefik_service_requests_total', 'ingress_requests_total') AND Value >= 1000000`).Scan(&stray); err != nil || stray != 0 {
		t.Errorf("夹带的入口请求数进了库：%d 行 %v", stray, err)
	}
	var claimed uint64
	if err := client.QueryRow(ctx, `SELECT count() FROM otel_metrics_gauge WHERE startsWith(ResourceAttributes['net.host.name'], 'machine/') AND (arrayExists(k -> startsWith(k, 'k8s.') AND k != 'k8s.cluster.name', mapKeys(ResourceAttributes)) OR mapContains(Attributes, 'k8s.node.name'))`).Scan(&claimed); err != nil || claimed != 0 {
		t.Errorf("还带着自称的 k8s.*：%d 行 %v", claimed, err)
	}
	var rows [2]uint64
	for i, name := range []string{machineOnce, machineTwice} {
		if err := client.QueryRow(ctx, `SELECT count() FROM otel_metrics_gauge WHERE MetricName = 'node_load1' AND ResourceAttributes['net.host.name'] = ?`, machine.HostID(name)).Scan(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	if rows[0] == 0 || rows[1] != 2*rows[0] {
		t.Fatalf("造的不对：送一遍的 %d 行，送两遍的 %d 行", rows[0], rows[1])
	}

	list, err := repo.ListMachineMetrics(ctx)
	if err != nil || len(list) != 2 || list[0].NodeName != machineOnce || list[1].NodeName != machineTwice {
		t.Fatalf("机器 %+v %v", list, err)
	}
	once, twice := list[0], list[1]
	if once.OS != "Ubuntu 24.04.1 LTS" || once.Kernel != "6.8.0-1-generic" || once.CPU.UsagePct != 20 || once.CPU.Cores != 1 || once.Memory.UsagePct != 75 || once.GetPrimaryDisk() == nil || once.GetPrimaryDisk().UsagePct != 60 ||
		once.Networks[0].RxBytesPerSec != 1000 || once.Networks[0].Carrier == nil || once.Networks[0].Carrier.Drops != 0 {
		t.Errorf("算出来的不对：%+v", once)
	}
	for _, m := range []*metrics.NodeMetrics{&once, &twice} {
		m.NodeName, m.Timestamp, m.Uptime = "", time.Time{}, 0
	}
	if !reflect.DeepEqual(once, twice) {
		t.Errorf("进了两遍的算出来不一样：\n%+v\n%+v", once, twice)
	}
	sameHistory(t, repo)
	checkScripts(t, client)

	daily, err := query.NewCapacityQueryRepository(client, nodes()).CapacityDaily(ctx, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var disks []metrics.NodeDiskDay
	for _, d := range daily.Disks {
		if strings.HasPrefix(d.Node, machine.HostPrefix) {
			d.Node = ""
			disks = append(disks, d)
		}
	}
	if len(disks)%2 != 0 || len(disks) == 0 || !slices.Equal(disks[:len(disks)/2], disks[len(disks)/2:]) || disks[0].MaxPct != 60 {
		t.Errorf("容量的原料：%+v", disks)
	}
}

// scriptSamples 第 i 次抓取时脚本的几样。report 每天 26 小时前跑过一次、两分半前又触发了一次并失败；tidy 停着；fresh 还没有触发过；
// backup 由 cron 跑，前一次失败、最近一次成功；stuck 还没有跑完
func scriptSamples(now, at time.Time, i int) []object {
	unit := func(name, kind, state string) object {
		return gauge(metrics.MetricUnitState, 1, at, map[string]any{"name": name, "state": state, "type": kind})
	}
	second := i >= 8 // 从第 8 次抓取起是后一次
	trigger, state, start, code := now.Add(-25*time.Hour), "inactive", now.Add(-20*time.Minute), 3.0
	if second {
		trigger, state, start, code = now.Add(-150*time.Second), "failed", now.Add(-3*time.Minute), 0
	}
	cron := map[string]any{"script": "backup", "user": "root"}
	stuck := map[string]any{"script": "stuck", "user": "app"}
	return []object{
		gauge(metrics.MetricTimerLastTrigger, float64(trigger.Unix()), at, map[string]any{"name": "report.timer"}),
		gauge(metrics.MetricTimerLastTrigger, float64(now.Add(-time.Hour).Unix()), at, map[string]any{"name": "tidy.timer"}),
		gauge(metrics.MetricTimerLastTrigger, 0, at, map[string]any{"name": "fresh.timer"}),
		unit("report.timer", "", "active"), unit("report.service", "oneshot", state),
		unit("tidy.timer", "", "inactive"), unit("tidy.service", "oneshot", "inactive"),
		unit("fresh.timer", "", "active"), unit("fresh.service", "oneshot", "inactive"), unit("sshd.service", "notify", "active"),
		gauge(metrics.MetricScriptStarted, float64(start.Unix()), at, cron), gauge(metrics.MetricScriptRunStart, float64(start.Unix()), at, cron),
		gauge(metrics.MetricScriptFinished, float64(start.Add(12*time.Second).Unix()), at, cron),
		gauge(metrics.MetricScriptDuration, 12, at, cron), gauge(metrics.MetricScriptExitCode, code, at, cron),
		gauge(metrics.MetricScriptStarted, float64(now.Add(-30*time.Minute).Unix()), at, stuck),
	}
}

func checkScripts(t *testing.T, client sdk.ClickHouseClient) {
	t.Helper()
	list, err := query.NewMachineScriptRepository(client).ListMachineScripts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range list {
		if s.Machine != machineTwice { // 每一批都进了两遍的那台，要与进一遍的一样
			continue
		}
		line := string(s.Kind) + " " + s.Name + " " + s.User
		if s.Paused {
			line += " paused"
		}
		for _, run := range s.Runs {
			line += " " + string(run.Result)
			if run.ExitCode != nil {
				line += fmt.Sprintf("(%d,%ds)", *run.ExitCode, *run.Seconds)
			}
		}
		if s.At.IsZero() || slices.ContainsFunc(s.Runs, func(r machine.ScriptRun) bool { return r.Start.IsZero() }) {
			t.Errorf("%s 少了时刻：%+v", s.Name, s)
		}
		got = append(got, line)
	}
	want := []string{"cron backup root failed(3,12s) ok(0,12s)", "cron stuck app running", "timer fresh ", "timer report  ok failed", "timer tidy  paused ok"}
	if !slices.Equal(got, want) {
		t.Errorf("脚本\n%q\n要\n%q", got, want)
	}
	if once := slices.DeleteFunc(slices.Clone(list), func(s machine.Script) bool { return s.Machine != machineOnce }); len(once) != len(want) {
		t.Errorf("另一台 %d 个", len(once))
	}
}

func sameHistory(t *testing.T, repo repository.MetricsQueryRepository) {
	t.Helper()
	var got [2]map[string][]metrics.Point
	for i, name := range []string{machineOnce, machineTwice} {
		var err error
		if got[i], err = repo.GetNodeMetricsHistory(context.Background(), machine.HostID(name), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if len(got[0]["cpu"]) < 3 || !reflect.DeepEqual(got[0], got[1]) {
		t.Errorf("曲线：\n%+v\n%+v", got[0], got[1])
	}
}
