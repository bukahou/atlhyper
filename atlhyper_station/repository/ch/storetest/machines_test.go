//go:build realstore

package storetest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	otlplogs "go.opentelemetry.io/proto/otlp/logs/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_station/repository"
	machinequery "AtlHyper/atlhyper_station/repository/ch/query/machine"
	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	podquery "AtlHyper/atlhyper_station/repository/ch/query/pod"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/atlhyper_station/service/machineintake"
	"AtlHyper/model/agentproto"
	"AtlHyper/model/command"
	"AtlHyper/model/machine"
	"AtlHyper/model/machine/macreading"
	"AtlHyper/model/metrics"
)

// 两台机器送的数一样，twice 的每一批都送了两遍（回执没送到、Station 又重启过的那种重送）。
// 都自称是集群里的那台节点、那个 Pod，还夹带入口的请求数
const (
	machineOnce  = machineOnceName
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
		list = append(list, healthSamples(at, i)...)
		body, err := json.Marshal(object{"resourceMetrics": []object{metricsOf(claims, list)}})
		if err != nil {
			t.Fatal(err)
		}
		containers := containerSamples(t, claims, at, i)
		for name, times := range map[string]int{machineOnce: 1, machineTwice: 2} {
			for range times { // 每次换一个转交的，不认得上一次的：两遍都进了库
				for _, body := range [][]byte{body, containers} {
					handOver(t, agentproto.MachineBatch{ID: "b", MachineID: name, MachineName: name, Signal: agentproto.SignalMetrics, ContentType: "application/json", Body: body})
				}
			}
		}
	}
	sendMac(t, now, steps)
	handOver(t, agentproto.MachineBatch{ID: "l", MachineID: machineOnce, MachineName: machineOnce, Signal: agentproto.SignalLogs, ContentType: "application/x-protobuf", Body: machineLogs(t, now)})
}

// sendMac 真的 Mac 报过的那一份，照同样的时刻送几次；累计的每次涨上去
func sendMac(t *testing.T, now time.Time, steps int) {
	t.Helper()
	samples, err := macreading.Samples()
	if err != nil {
		t.Fatal(err)
	}
	for i := range steps {
		at := now.Add(-time.Duration(steps-1-i) * 15 * time.Second)
		var list []object
		for _, s := range samples {
			labels := map[string]any{}
			for key, value := range s.Labels {
				labels[key] = value
			}
			if s.Cumulative {
				list = append(list, sum(s.Name, s.Value+15*float64(i)*s.PerSecond, at, labels))
			} else {
				list = append(list, gauge(s.Name, s.Value, at, labels))
			}
		}
		body, err := json.Marshal(object{"resourceMetrics": []object{metricsOf(map[string]any{"service.name": "node-exporter"}, list)}})
		if err != nil {
			t.Fatal(err)
		}
		handOver(t, agentproto.MachineBatch{ID: "b", MachineID: macreading.Name, MachineName: macreading.Name, Signal: agentproto.SignalMetrics, ContentType: "application/json", Body: body})
	}
}

func handOver(t *testing.T, b agentproto.MachineBatch) {
	t.Helper()
	if got := machineintake.NewForwarder(machine.CollectorAddress, machine.CollectorAppsAddress).Forward(context.Background(), []agentproto.MachineBatch{b})[0].Outcome; got != agentproto.OutcomeStored {
		t.Fatalf("采集器没有收下 %s 的 %s：%s", b.MachineName, b.Signal, got)
	}
}

const webID, workerID = "3f2a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718", "aa2a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718"

// workerStops 第几次采样时 shop-worker 停了
const workerStops = 8

// containerSamples 第 i 次看到的容器：shop-web 一直在，shop-worker 后来停了。自称是集群里那个 Pod 的
func containerSamples(t *testing.T, claims object, at time.Time, i int) []byte {
	t.Helper()
	var list []object
	for id, name := range map[string]string{webID: "shop-web", workerID: "shop-worker"} {
		if name == "shop-worker" && i >= workerStops {
			continue
		}
		own := maps.Clone(claims)
		own["container.id"], own["container.name"], own["container.image.name"], own["container.runtime"] = id, name, "shop/web:2.4.1", "docker"
		own[metrics.LabelComposeProject], own[metrics.LabelComposeOneOff] = "shop", "False" // 官方的接收器把标签也写在资源上
		list = append(list, metricsOf(own, []object{gauge(metrics.MetricContainerCPU, 12.5, at, nil), gauge(metrics.MetricContainerUptime, float64(3600+15*i), at, nil),
			sum(metrics.MetricContainerMemory, 182<<20, at, nil), sum(metrics.MetricContainerRestarts, 2, at, nil)}))
	}
	list = append(list, metricsOf(claims, programSamples(at)))
	stopped := at.Add(-time.Duration(max(i-workerStops, -240)) * 15 * time.Second) // 停下来时目录变了一次，之后不再变
	for id, changed := range map[string]time.Time{webID: at.Add(-time.Hour), workerID: stopped} {
		own := maps.Clone(claims)
		own[metrics.AttrFileName] = id
		list = append(list, metricsOf(own, []object{sum(metrics.MetricFileChanged, float64(changed.Unix()), at, nil)}))
	}
	list = append(list, metricsOf(claims, []object{gauge(metrics.MetricFileCount, 2, at, nil)}))
	body, err := json.Marshal(object{"resourceMetrics": list})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// machineLogs 三种来源各两条，都自称是集群里的那个应用
func machineLogs(t *testing.T, now time.Time) []byte {
	t.Helper()
	text := func(s string) *common.AnyValue {
		return &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: s}}
	}
	pairs := func(list ...string) (out []*common.KeyValue) {
		for i := 0; i < len(list); i += 2 {
			out = append(out, &common.KeyValue{Key: list[i], Value: text(list[i+1])})
		}
		return out
	}
	journal := func(message, priority string) *common.AnyValue {
		return &common.AnyValue{Value: &common.AnyValue_KvlistValue{KvlistValue: &common.KeyValueList{Values: pairs("MESSAGE", message, "PRIORITY", priority, "SYSLOG_IDENTIFIER", "report", "_SYSTEMD_UNIT", "report.service")}}}
	}
	container := "/var/lib/docker/containers/" + webID + "/" + webID + "-json.log"
	var records []*otlplogs.LogRecord
	for i, r := range []*otlplogs.LogRecord{
		{Body: journal("cannot connect to db-replica", "3")}, {Body: journal("disk is getting full", "4")},
		{Body: text(`level=error msg="connection refused"`), Attributes: pairs("log.file.path", container, "log.iostream", "stderr")}, {Body: text("listening"), Attributes: pairs("log.file.path", container)},
		{Body: text("copied 12 files"), Attributes: pairs("log.file.path", "/var/log/backup/today.log")}, {Body: text("done"), Attributes: pairs("log.file.path", "/var/log/backup/today.log", "service.name", service)},
	} {
		r.TimeUnixNano = uint64(now.Add(time.Duration(i-10) * time.Second).UnixNano())
		records = append(records, r)
	}
	body, err := proto.Marshal(&collogs.ExportLogsServiceRequest{ResourceLogs: []*otlplogs.ResourceLogs{{Resource: &resource.Resource{Attributes: pairs("service.name", service, "k8s.pod.name", podName)},
		ScopeLogs: []*otlplogs.ScopeLogs{{LogRecords: records}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// checkMachineLogs 日志只在自己那张表里，集群里那个应用的一条都没有多；级别认得出，容器写的是名字
func checkMachineLogs(t *testing.T, client sdk.ClickHouseClient) {
	t.Helper()
	ctx := context.Background()
	var stray uint64
	if err := client.QueryRow(ctx, `SELECT count() FROM otel_logs WHERE startsWith(ServiceName, 'machine/') OR Body IN ('copied 12 files', 'done', 'listening')`).Scan(&stray); err != nil || stray != 0 {
		t.Errorf("混进了集群的日志：%d 条 %v", stray, err)
	}
	var claimed uint64
	if err := client.QueryRow(ctx, `SELECT count() FROM `+machine.LogsTable+` WHERE ServiceName != 'machine/`+machineOnce+`' OR mapContains(ResourceAttributes, 'k8s.pod.name') OR mapContains(LogAttributes, 'service.name')`).Scan(&claimed); err != nil || claimed != 0 {
		t.Errorf("还带着自称的：%d 条 %v", claimed, err)
	}
	repo := machinequery.NewMachineLogRepository(client)
	got, err := repo.QueryMachineLogs(ctx, command.QueryMachineLogsParams{Machine: machineOnce, TimeWindow: command.TimeWindow{Since: "1h"}, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range got.Logs {
		lines = append(lines, strings.Join([]string{e.Level, e.Source, e.Origin, e.Stream, e.Body}, "|"))
	}
	want := []string{"other|file|/var/log/backup/today.log||done", "other|file|/var/log/backup/today.log||copied 12 files", "other|container|shop-web||listening",
		`error|container|shop-web|stderr|level=error msg="connection refused"`, "warn|journal|report.service||disk is getting full", "error|journal|report.service||cannot connect to db-replica"}
	if !slices.Equal(lines, want) {
		t.Errorf("日志\n%s\n要\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if got.Total != 6 || got.Levels.Error != 2 || len(got.Points) == 0 || len(got.Origins) != 3 || got.Origins[0].Count != 2 {
		t.Errorf("共 %d 条，%+v，来源 %+v", got.Total, got.Levels, got.Origins)
	}
	one, err := repo.QueryMachineLogs(ctx, command.QueryMachineLogsParams{Machine: machineOnce, Source: machine.LogSourceContainer, Origin: "shop-web", Level: "error", TimeWindow: command.TimeWindow{Since: "1h"}})
	if err != nil || one.Total != 1 || len(one.Logs) != 1 {
		t.Errorf("按容器的名字筛：%+v %v", one, err)
	}
	if other, err := repo.QueryMachineLogs(ctx, command.QueryMachineLogsParams{Machine: machineTwice, TimeWindow: command.TimeWindow{Since: "1h"}}); err != nil || other.Total != 0 {
		t.Errorf("另一台的：%+v %v", other, err)
	}
}

// checkContainers 只列最近一次看到的；进了两遍的那台与进一遍的一样
func checkContainers(t *testing.T, client sdk.ClickHouseClient) {
	t.Helper()
	list, err := machinequery.NewMachineContainerRepository(client).ListMachineContainers(context.Background())
	if err != nil || len(list) != 2 || list[0].Machine != machineOnce || list[1].Machine != machineTwice {
		t.Fatalf("%+v %v", list, err)
	}
	for _, m := range list {
		if len(m.List) != 1 || m.At.IsZero() {
			t.Fatalf("%+v", m)
		}
		if len(m.Stopped) != 1 || m.Stopped[0].ID != workerID || m.At.Sub(m.Stopped[0].ChangedAt) != 2*time.Minute || m.Partial || !m.SeenAt.Equal(m.At) {
			t.Errorf("%s 停着的 %+v", m.Machine, m)
		}
		c := m.List[0]
		if c.ID != webID || c.Name != "shop-web" || c.Image != "shop/web:2.4.1" || c.Project != "shop" || c.OneOff || c.CPUPct == nil || *c.CPUPct != 12.5 || c.MemoryBytes != 182<<20 || c.Restarts != 2 || c.UptimeSeconds < 3600 {
			t.Errorf("%s 的 %+v", m.Machine, c)
		}
	}
}

// 冒充不了集群里的节点，也夹带不了别的指标；同一批进了两遍的，查出来的数与进一遍的一样
func checkMachines(t *testing.T, client sdk.ClickHouseClient) {
	ctx := context.Background()
	repo := nodequery.NewMetricsQueryRepository(client, nodes())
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
	if err != nil || len(list) != 3 || list[0].NodeName != machineOnce || list[1].NodeName != machineTwice || list[2].NodeName != macreading.Name {
		t.Fatalf("机器 %+v %v", list, err)
	}
	if err := macreading.CheckStation(list[2]); err != nil {
		t.Errorf("真的 Mac 报过的那一份：%v", err)
	}
	once, twice := list[0], list[1]
	if once.OS != "Ubuntu 24.04.1 LTS" || once.Kernel != "6.8.0-1-generic" || once.CPU.UsagePct != 20 || once.CPU.Cores != 1 || once.Memory.UsagePct != 75 || once.GetPrimaryDisk() == nil || once.GetPrimaryDisk().UsagePct != 60 ||
		once.Networks[0].RxBytesPerSec != 1000 || once.Networks[0].Carrier == nil || once.Networks[0].Carrier.Drops != 0 {
		t.Errorf("算出来的不对：%+v", once)
	}
	checkHealth(t, once.Health)
	for _, m := range []*metrics.NodeMetrics{&once, &twice} {
		m.NodeName, m.Timestamp, m.Uptime = "", time.Time{}, 0
	}
	if !reflect.DeepEqual(once, twice) {
		t.Errorf("进了两遍的算出来不一样：\n%+v\n%+v", once, twice)
	}
	sameHistory(t, repo)
	checkScripts(t, client)
	checkContainers(t, client)
	checkMachineLogs(t, client)

	daily, err := podquery.NewCapacityQueryRepository(client, nodes()).CapacityDaily(ctx, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var disks []metrics.NodeDiskDay
	for _, d := range daily.Disks {
		if strings.HasPrefix(d.Node, machine.HostPrefix) && d.Node != machine.HostID(macreading.Name) {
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
	list, err := machinequery.NewMachineScriptRepository(client).ListMachineScripts(context.Background())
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

// programSamples 每个程序用了多少：整台、一个脚本、一个知道名字的容器、一个不知道的
func programSamples(at time.Time) []object {
	const unknownID = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	who := func(kind metrics.ProgramKind, more ...string) map[string]any {
		attrs := map[string]any{metrics.AttrProgramKind: string(kind)}
		for i := 0; i < len(more); i += 2 {
			attrs[more[i]] = more[i+1]
		}
		return attrs
	}
	script := []string{metrics.AttrProgramUnit, "cron.service", metrics.AttrProgramName, "backup.py"}
	written := func(value float64, attrs map[string]any) object { // 15 秒里的增量
		one := sum(metrics.MetricProgramDiskIO, value, at, attrs)
		one["sum"].(object)["aggregationTemporality"] = 1
		one["sum"].(object)["dataPoints"].([]object)[0]["startTimeUnixNano"] = nanos(at.Add(-15 * time.Second))
		return one
	}
	return []object{
		gauge(metrics.MetricProgramsOff, 1, at, map[string]any{}),
		gauge(metrics.MetricProgramCPU, 0.5, at, who(metrics.ProgramTotal)),
		gauge(metrics.MetricProgramCPU, 0.3, at, who(metrics.ProgramService, script...)),
		gauge(metrics.MetricProgramCPU, 0.1, at, who(metrics.ProgramContainer, metrics.AttrContainerID, webID)),
		gauge(metrics.MetricProgramCPU, 0.05, at, who(metrics.ProgramContainer, metrics.AttrContainerID, unknownID)),
		sum(metrics.MetricProgramMemory, 600, at, who(metrics.ProgramTotal)),
		written(3000, who(metrics.ProgramTotal, metrics.AttrDiskDirection, metrics.DiskWrite)),
		written(1500, who(metrics.ProgramService, append(script, metrics.AttrDiskDirection, metrics.DiskWrite)...)),
	}
}

func checkPrograms(t *testing.T, repo repository.MetricsQueryRepository) {
	t.Helper()
	for _, name := range []string{machineOnce, machineTwice} { // 送过两遍的也一样
		// 正好一小时：CPU 与别的几样一格不一样宽（多出一点点就都换成更宽的那一档）
		now := time.Now()
		usage, err := repo.ProgramUsage(context.Background(), machine.HostID(name), now.Add(-time.Hour), now)
		if err != nil {
			t.Fatal(err)
		}
		if len(usage.Lists) < 2 || usage.Lists[0].StepSeconds == usage.Lists[1].StepSeconds {
			t.Fatalf("%s：要两种不一样宽的格子一起查：%+v", name, usage.Lists)
		}
		text := ""
		for _, list := range usage.Lists {
			text += fmt.Sprintf("%s %.0f:", list.Resource, list.Total[0])
			for _, row := range list.Rows {
				text += fmt.Sprintf(" %s%s/%s=%.0f", row.Unit, row.Container, row.Program, row.Values[0])
			}
			text += "\n"
		}
		if want := "cpu 50: cron/backup.py=30 shop-web/=10 fedcba987654/=5\nmemory 600:\ndisk 200: cron/backup.py=100\nwrite 200: cron/backup.py=100\n"; text != want || !usage.Reported || !usage.Alive || !usage.Off {
			t.Errorf("%s 每个程序的用量\n有 %s\n要 %s", name, text, want)
		}
	}
}

func sameHistory(t *testing.T, repo repository.MetricsQueryRepository) {
	t.Helper()
	checkPrograms(t, repo)
	var got [2]map[string][]metrics.Point
	to := time.Now()
	from := to.Add(-time.Hour)
	for i, name := range []string{machineOnce, machineTwice} {
		var err error
		if got[i], err = repo.GetNodeMetricsHistory(context.Background(), machine.HostID(name), from, to); err != nil {
			t.Fatal(err)
		}
	}
	if len(got[0]["cpu"]) < 3 || !reflect.DeepEqual(got[0], got[1]) {
		t.Fatalf("曲线：\n%+v\n%+v", got[0], got[1])
	}
	// 写明起止的一段：后面的不带进来
	cut := got[0]["cpu"][1].Timestamp
	early, err := repo.GetNodeMetricsHistory(context.Background(), machine.HostID(machineOnce), from, cut)
	if err != nil || len(early["cpu"]) != 1 || !early["cpu"][0].Timestamp.Equal(got[0]["cpu"][0].Timestamp) {
		t.Errorf("只看到 %s 为止：%+v（%v）", cut, early["cpu"], err)
	}
}
