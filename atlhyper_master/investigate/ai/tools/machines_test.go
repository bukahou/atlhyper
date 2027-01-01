package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

type fakeMachineReader struct{}

func (fakeMachineReader) ListMachines(context.Context, string) (*model.MachineList, error) {
	cpu, memory, disk, at, since := 3.0, 28.0, 61.0, "2026-12-29T05:59:48Z", "2026-12-29T05:42:00Z"
	return &model.MachineList{Silent: 1, Intake: model.MachineIntakeReady, Machines: []model.MachineView{
		{ID: "1", Name: "backup-01", OS: "Ubuntu 24.04.1 LTS", CPUCores: 4, CPUPct: &cpu, MemoryPct: &memory, DiskPct: &disk, State: model.MachineOK, Status: model.ViewStatus{Code: "ok"}, LastSeenAt: &at, CreatedBy: "Admin"},
		{ID: "2", Name: "edge-02", DiskPct: &disk, State: model.MachineSilent, Status: model.ViewStatus{Code: "unknown"}, LastSeenAt: &since, SilentSince: &since},
	}}, nil
}

func (f fakeMachineReader) GetMachine(_ context.Context, id string) (*model.MachineDetail, error) {
	list, _ := f.ListMachines(context.Background(), "")
	out := &model.MachineDetail{Machine: list.Machines[0], Silences: []model.MachineSilence{{StartedAt: "2026-12-28T00:00:00Z", Seconds: 600}}, Hardware: model.HardwareFindings{Checks: 3, Issues: []model.HardwareIssue{}}}
	code := 1
	out.Scripts = []model.MachineScript{
		{Kind: "cron", Name: "backup", User: "root", State: model.ScriptFailed, ExitCode: &code, Runs: 3, Failures: 1},
		{Kind: "timer", Name: "logrotate", Builtin: true, State: model.ScriptOK},
		{Kind: "timer", Name: "fwupd-refresh", Builtin: true, State: model.ScriptFailed},
	}
	out.Containers = []model.MachineContainer{{Name: "shop-worker", State: model.ContainerStopped, Alerting: true}, {Name: "redis", State: model.ContainerRunning, CPUPct: new(float64)}}
	out.LogDrop = &model.MachineLogDrop{Lines: 9}
	out.Apps.Services = []model.MachineService{{Namespace: "_outside.shop", Name: "ledger", Traced: true, RPS: 2, ErrorPct: 1.5}, {Namespace: "_outside", Name: "stock"}}
	out.Apps.Drops = []model.MachineAppDrop{{Kind: "traces", Items: 77}}
	nm := metrics.NodeMetrics{Disks: []metrics.NodeDisk{{MountPoint: "/", UsagePct: 61}, {MountPoint: "/data", UsagePct: 12}}}
	out.Node = &model.NodeMetricsView{NodeMetrics: nm, Volumes: model.NodeVolumesOf(&nm, nil), NIC: model.NodeNICView{State: model.NICSteady}}
	return out, nil
}

// 列得出、查得到；没有声音的不给 CPU 与内存的数，也不带「谁登记的」
func TestQueryMachines(t *testing.T) {
	ctx := context.Background()
	out, err := queryMachines(ctx, fakeMachineReader{}, "c1", "")
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Machines []map[string]any }
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list.Machines) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	silent := list.Machines[1]
	if v, given := silent["cpuPct"]; !given || v != nil || silent["state"] != "silent" || silent["diskPct"] != 61.0 || silent["status"] != nil {
		t.Errorf("没有声音的：%v", silent)
	}
	if strings.Contains(out, "Admin") {
		t.Errorf("带出了谁登记的：%s", out)
	}
	if out, err = queryMachines(ctx, fakeMachineReader{}, "c1", "backup-01"); err != nil || !strings.Contains(out, `"/data"`) || !strings.Contains(out, `"seconds":600`) || strings.Contains(out, "cpuTempC") {
		t.Errorf("%v %s", err, out)
	}
	if !strings.Contains(out, `"exitCode":1`) || !strings.Contains(out, "fwupd-refresh") || strings.Contains(out, "logrotate") {
		t.Errorf("脚本：自己的都列，系统自带的只列有事的：%s", out)
	}
	if !strings.Contains(out, `"name":"shop-worker","state":"stopped","restarts":0,"alerting":true`) || !strings.Contains(out, `"cpuPct":0`) || !strings.Contains(out, `"lines":9`) {
		t.Errorf("容器、没有存下来的日志：%s", out)
	}
	if !strings.Contains(out, `"namespace":"_outside.shop","name":"ledger","rps":2,"errorPct":1.5,"p95Ms":0`) || !strings.Contains(out, `"namespace":"_outside","name":"stock","lastSeenAt"`) || !strings.Contains(out, `"items":77`) {
		t.Errorf("上面的服务：闲着的不写成 0；丢了多少：%s", out)
	}
	if _, err = queryMachines(ctx, fakeMachineReader{}, "c1", "node-1"); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("没有这一台：%v", err)
	}
}

// 跑在外面的机器上的服务：说清在哪台上，不带工作负载那一项（空着的会被当成没起来）；集群里的不带这一项
func TestServiceForModel_Outside(t *testing.T) {
	d := &model.ServiceDetailView{Service: model.ServiceRow{Name: "ledger", Namespace: "_outside.shop", Traced: true, RPS: 2, Outside: &model.ServiceOutside{Machines: []string{"docker-01"}}}}
	out, err := marshal(serviceForModel(d, "15 分钟"))
	if err != nil || !strings.Contains(out, `"outsideMachines":["docker-01"]`) || !strings.Contains(out, "不在集群里的机器上") || strings.Contains(out, `"workload"`) {
		t.Errorf("%v %s", err, out)
	}
	d.Service.Outside = nil
	if out, _ := marshal(serviceForModel(d, "15 分钟")); strings.Contains(out, "outsideMachines") || !strings.Contains(out, `"workload"`) {
		t.Errorf("集群里的：%s", out)
	}
}
