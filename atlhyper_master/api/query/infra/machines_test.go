package infra

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/machines/containers"
	"AtlHyper/atlhyper_master/machines/scripts"
	"AtlHyper/atlhyper_master/machines/updates"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model/agent"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
)

var machineNow = time.Date(2026, 12, 29, 6, 0, 0, 0, time.UTC)

type fakeRegistry struct {
	carried  machines.Carried
	updates  map[string]updates.Update
	auto     bool
	stopped  []string
	machines []machines.Machine
	ready    bool
	last     map[string]*metrics.NodeMetrics
	silences []database.MachineSilence
	scripts  []scripts.Script

	containers  []containers.Container
	dockerAt    time.Time
	dockerFresh bool
	logDrop     *machine.LogDrop
}

func (f *fakeRegistry) Scripts(context.Context, machines.Machine) []scripts.Script { return f.scripts }

func (f *fakeRegistry) List(string) []machines.Machine { return f.machines }
func (f *fakeRegistry) Get(id string) (machines.Machine, bool) {
	for _, m := range f.machines {
		if m.ID == id {
			return m, true
		}
	}
	return machines.Machine{}, false
}
func (f *fakeRegistry) StationReady(string) bool { return f.ready }

func (f *fakeRegistry) CompareProgram(m machines.Machine) (machines.ProgramState, machines.ProgramWhy) {
	if m.Installed == nil {
		return machines.ProgramUnknown, ""
	}
	return machines.ProgramWeb, ""
}
func (f *fakeRegistry) CanUpdate(m machines.Machine) bool { return m.Installed != nil }
func (f *fakeRegistry) RerunCommand(m machines.Machine) string {
	if m.Installed == nil {
		return ""
	}
	return "sudo rerun " + m.Installed.Program
}
func (f *fakeRegistry) CarriedProgram() (machines.Carried, bool) {
	return f.carried, f.carried.Version != ""
}
func (f *fakeRegistry) LatestUpdate(m machines.Machine) (updates.Update, bool) {
	u, ok := f.updates[m.ID]
	return u, ok
}
func (f *fakeRegistry) AutoUpdate(string) bool           { return f.auto }
func (f *fakeRegistry) UpdatesStoppedAt(string) []string { return f.stopped }
func (f *fakeRegistry) Silences(context.Context, string, int) ([]database.MachineSilence, error) {
	return f.silences, nil
}
func (f *fakeRegistry) LastReading(m machines.Machine) *metrics.NodeMetrics { return f.last[m.Name] }

type machineStore struct {
	querytest.MockStore
	snap   *cluster.ClusterSnapshot
	status string
}

func (s *machineStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }
func (s *machineStore) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "c1", Status: s.status}}, nil
}

func reading(name string, cpu, memory, disk float64) metrics.NodeMetrics {
	return metrics.NodeMetrics{NodeName: name, OS: "Ubuntu 24.04.1 LTS", CPU: metrics.NodeCPU{Cores: 4, UsagePct: cpu}, Memory: metrics.NodeMemory{TotalBytes: 8 << 30, UsagePct: memory},
		Disks: []metrics.NodeDisk{{MountPoint: "/", Device: "/dev/sda2", TotalBytes: 100 << 30, UsagePct: disk, AwaitWriteMs: 2000}}}
}

func percent(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func TestListMachines_States(t *testing.T) {
	seen := machineNow.Add(-10 * time.Second)
	quiet := machineNow.Add(-20 * time.Minute)
	last := reading("silent", 50, 60, 72)
	registry := &fakeRegistry{ready: true, last: map[string]*metrics.NodeMetrics{"silent": &last}, machines: []machines.Machine{
		{ID: "1", ClusterID: "c1", Name: "ok", LastSeenAt: seen},
		{ID: "2", ClusterID: "c1", Name: "tight", LastSeenAt: seen},
		{ID: "3", ClusterID: "c1", Name: "silent", LastSeenAt: quiet, SilentSince: quiet},
		{ID: "4", ClusterID: "c1", Name: "off", LastSeenAt: quiet, SilentSince: quiet, SometimesOff: true},
		{ID: "5", ClusterID: "c1", Name: "never"},
	}}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		MetricsNodes: []metrics.NodeMetrics{reading("never", 1, 1, 1)}, // 集群里的节点，名字一样也不能拿来当机器的读数
		Machines:     []metrics.NodeMetrics{reading("ok", 3, 28, 61), reading("tight", 3, 96, 61), reading("silent", 50, 60, 72)},
	}}
	q := NewMachineQuery(&machineStore{snap: snap, status: agentmodel.StatusOnline}, MachineDeps{Registry: registry, PublicURL: "https://atlhyper.example.com"})
	q.clock = func() time.Time { return machineNow }
	list, err := q.ListMachines(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if list.Silent != 1 || list.Intake != model.MachineIntakeReady || list.PublicURL == "" || list.SilentAfterSeconds != 300 {
		t.Errorf("%+v", list)
	}
	want := map[string]string{
		"ok": "ok ok 3 28 61", "tight": "ok memory_tight 3 96 61", "silent": "silent unknown - - 72", "off": "off unknown - - -", "never": "waiting unknown - - -",
	}
	for _, m := range list.Machines {
		if got := strings.Join([]string{string(m.State), m.Status.Code, percent(m.CPUPct), percent(m.MemoryPct), percent(m.DiskPct)}, " "); got != want[m.Name] {
			t.Errorf("%s：%s，应是 %s", m.Name, got, want[m.Name])
		}
	}
}

// 接不了时说得出为什么；Station 没有来取时不说机器没有声音，写说不出
func TestListMachines_Intake(t *testing.T) {
	withTelemetry := &cluster.ClusterSnapshot{Telemetry: cluster.TelemetryClickHouse, OTel: &cluster.OTelSnapshot{}}
	for _, c := range []struct {
		name  string
		store machineStore
		want  model.MachineIntake
	}{
		{"没连着", machineStore{snap: withTelemetry, status: agentmodel.StatusOffline}, model.MachineIntakeOffline},
		{"连着、不来取：旧版", machineStore{snap: withTelemetry, status: agentmodel.StatusOnline}, model.MachineIntakeOutdated},
		{"没有装遥测", machineStore{snap: &cluster.ClusterSnapshot{Telemetry: cluster.TelemetryNone}, status: agentmodel.StatusOnline}, model.MachineIntakeNoTelemetry},
	} {
		registry := &fakeRegistry{machines: []machines.Machine{{ID: "1", ClusterID: "c1", Name: "ok", LastSeenAt: machineNow}}}
		list, err := NewMachineQuery(&c.store, MachineDeps{Registry: registry}).ListMachines(context.Background(), "c1")
		if err != nil || list.Intake != c.want || list.Machines[0].State != model.MachineUnknown || list.Silent != 0 {
			t.Errorf("%s：%+v %v", c.name, list, err)
		}
	}
}

func TestGetMachine(t *testing.T) {
	began, ended := machineNow.Add(-3*time.Hour), machineNow.Add(-2*time.Hour)
	registry := &fakeRegistry{ready: true, machines: []machines.Machine{{ID: "1", ClusterID: "c1", Name: "ok", LastSeenAt: machineNow}},
		silences: []database.MachineSilence{{StartedAt: machineNow.Add(-10 * time.Minute)}, {StartedAt: began, EndedAt: &ended}}}
	q := NewMachineQuery(&machineStore{snap: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{reading("ok", 3, 28, 61)}}}, status: agentmodel.StatusOnline}, MachineDeps{Registry: registry})
	q.clock = func() time.Time { return machineNow }
	d, err := q.GetMachine(context.Background(), "1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Node == nil || d.Node.NodeName != "ok" || d.Node.Role != "" || len(d.Silences) != 2 || d.Silences[0].Seconds != 600 || d.Silences[0].EndedAt != nil || d.Silences[1].Seconds != 3600 {
		t.Errorf("%+v", d)
	}
	// 硬件：磁盘写入要两秒，指得出来；不与别的机器比
	if d.Hardware.Checks == 0 || len(d.Hardware.Issues) != 1 || d.Hardware.Issues[0].Part != model.HardwarePartDiskAwait || d.Hardware.Issues[0].AboveOthers != nil {
		t.Errorf("硬件 %+v", d.Hardware)
	}
	if d, err := q.GetMachine(context.Background(), "nobody"); d != nil || err != nil {
		t.Errorf("没有这一台：%+v %v", d, err)
	}
}

// 硬件健康：外面的机器单独列；集群的矩阵、速览、项数与「比别的节点高多少」都不受它影响
func TestGetHardwareHealth_MachinesListedApart(t *testing.T) {
	ctx := context.Background()
	nodes := []metrics.NodeMetrics{reading("node-1", 3, 28, 61), reading("node-2", 3, 28, 61)}
	health := func(outside ...metrics.NodeMetrics) *model.HardwareHealthResponse {
		q := NewOTelQuery(&machineStore{snap: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MetricsNodes: nodes, Machines: outside}}}, nil)
		out, err := q.GetHardwareHealth(ctx, "c1")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before, after := health(), health(reading("backup-01", 3, 28, 61))
	if len(after.Rows) != 2 || after.Checks != before.Checks || len(after.Issues) != len(before.Issues) || after.Summary.WarningNodes != before.Summary.WarningNodes {
		t.Errorf("集群的变了：%+v → %+v", before, after)
	}
	if before.Machines.Checks != 0 || before.Machines.Issues == nil || after.Machines.Checks == 0 || len(after.Machines.Issues) != 1 || after.Machines.Issues[0].NodeName != "backup-01" {
		t.Errorf("外面的机器 %+v → %+v", before.Machines, after.Machines)
	}
}
