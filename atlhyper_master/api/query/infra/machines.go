package infra

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/machines/containers"
	"AtlHyper/atlhyper_master/machines/scripts"
	"AtlHyper/atlhyper_master/machines/updates"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/agent"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
)

// shownSilences 详情里列最近几次没有声音
const shownSilences = 10

// MachineRegistry 登记着的机器与它们有没有声音（machines.Service 满足）
type MachineRegistry interface {
	List(clusterID string) []machines.Machine
	Get(id string) (machines.Machine, bool)
	StationReady(clusterID string) bool
	Silences(ctx context.Context, id string, limit int) ([]database.MachineSilence, error)
	LastReading(m machines.Machine) *metrics.NodeMetrics
	Scripts(ctx context.Context, m machines.Machine) []scripts.Script
	Containers(m machines.Machine) (list []containers.Container, at time.Time, fresh bool)
	LogDrop(m machines.Machine) *machine.LogDrop
	AppDrops(m machines.Machine) []machine.AppDrop

	CompareProgram(m machines.Machine) (machines.ProgramState, machines.ProgramWhy)
	CanUpdate(m machines.Machine) bool
	RerunCommand(m machines.Machine) string
	CarriedProgram() (machines.Carried, bool)
	LatestUpdate(m machines.Machine) (updates.Update, bool)
	AutoUpdate(clusterID string) bool
	UpdatesStoppedAt(clusterID string) []string
}

// MachineDeps MachineQuery 要的
type MachineDeps struct {
	Registry  MachineRegistry
	PublicURL string // 配置里写着的对外地址；没写为空
	// Disks 各块盘大约哪天满，节点页也用它；nil = 没接，数据盘只看还剩多少
	Disks DiskForecaster
	// Health 每块盘的健康等，节点页也用它；nil = 没接，没有以前的可比
	Health HealthSource
}

// MachineQuery 不在 K8s 里的机器（满足 service.QueryMachines）
type MachineQuery struct {
	store     datahub.Store
	registry  MachineRegistry
	publicURL string
	health    HealthSource
	disks     DiskForecaster // 各块盘大约哪天满；nil = 没接
	clock     func() time.Time
}

// NewMachineQuery 见 MachineDeps
func NewMachineQuery(store datahub.Store, deps MachineDeps) *MachineQuery {
	return &MachineQuery{store: store, registry: deps.Registry, publicURL: deps.PublicURL, disks: deps.Disks, health: deps.Health, clock: time.Now}
}

// ListMachines 一个集群下面的机器，按名字排
func (q *MachineQuery) ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	intake, err := q.intake(clusterID, snap)
	if err != nil {
		return nil, err
	}
	out := &model.MachineList{Machines: []model.MachineView{}, Intake: intake, PublicURL: q.publicURL, SilentAfterSeconds: int(machines.SilentAfter.Seconds())}
	for _, m := range q.registry.List(clusterID) {
		view, reading := q.view(m, snap)
		view.Reading = reading
		_, containers, docker := q.dockerView(m, view.CPUCores)
		view.Docker = docker
		if m.SilentSince.IsZero() { // 没有声音的说不出脚本、容器现在怎样
			_, view.Scripts = scriptViews(q.registry.Scripts(ctx, m))
			view.Containers = containers
		}
		if view.State == model.MachineSilent {
			out.Silent++
		}
		out.Machines = append(out.Machines, view)
	}
	out.Updates = q.updates(clusterID, out.Machines)
	return out, nil
}

// GetMachine 一台的详情；没有这台时为 nil
func (q *MachineQuery) GetMachine(ctx context.Context, id string) (*model.MachineDetail, error) {
	m, ok := q.registry.Get(id)
	if !ok {
		return nil, nil
	}
	snap, err := q.store.GetSnapshot(m.ClusterID)
	if err != nil {
		return nil, err
	}
	silences, err := q.registry.Silences(ctx, id, shownSilences)
	if err != nil {
		return nil, err
	}
	out := &model.MachineDetail{ClusterID: m.ClusterID, Silences: []model.MachineSilence{}, Hardware: machineHardware(nil), Notes: []model.Phrase{}}
	out.Machine, out.Node = q.view(m, snap)
	out.Scripts, out.Machine.Scripts = scriptViews(q.registry.Scripts(ctx, m))
	out.Containers, out.Machine.Containers, out.Machine.Docker = q.dockerView(m, out.Machine.CPUCores)
	out.LogDrop = logDropView(q.registry.LogDrop(m))
	out.Apps = machineApps(m, snap, q.registry.AppDrops(m), q.clock())
	if out.Node != nil {
		gauges := nodeGauges(out.Node, nil) // 外面的机器还没有学平时的样子
		out.Gauges = &gauges
		out.Hardware = machineHardware([]metrics.NodeMetrics{out.Node.NodeMetrics})
		out.Notes = append(out.Notes, phrases.NodeSystemNow(out.Node)...)
		if killed := phrases.NodeOOMKilled(out.Node, q.clock()); killed != nil {
			out.Notes = append(out.Notes, *killed)
		}
	}
	for _, s := range silences {
		end := q.clock()
		if s.EndedAt != nil {
			end = *s.EndedAt
		}
		out.Silences = append(out.Silences, model.MachineSilence{StartedAt: stampOf(s.StartedAt), EndedAt: optionalStamp(s.EndedAt), Seconds: int64(end.Sub(s.StartedAt).Seconds())})
	}
	return out, nil
}

// view 一台现在怎样；node 是它现在的指标，没有读数为 nil
func (q *MachineQuery) view(m machines.Machine, snap *cluster.ClusterSnapshot) (view model.MachineView, node *model.NodeMetricsView) {
	view = model.MachineView{ID: m.ID, Name: m.Name, SometimesOff: m.SometimesOff, State: q.state(m), Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown},
		CreatedAt: stampOf(m.CreatedAt), CreatedBy: m.CreatedBy, TokenIssuedAt: stampOf(m.TokenIssuedAt)}
	view.Collect, view.Outdated, view.Reads = model.MachineCollect{Logs: string(m.Collect.Logs), Docker: m.Collect.Docker, Files: m.Collect.Files, Apps: m.Collect.Apps, Programs: new(!m.Collect.NoPrograms)}, m.Outdated(), readsOf(m.Installed)
	view.OldInstall, view.Switching, view.OfficialPrograms, view.FollowsChanges = m.InstalledByOlder(), m.Switching(), m.OfficialPrograms(), m.FollowsChanges()
	view.Program, view.Lacks, view.RerunCommand = q.program(m), lacksOf(m.Installed), q.registry.RerunCommand(m)
	if m.Installed != nil {
		view.Model = m.Installed.Model
	}
	if !m.LastSeenAt.IsZero() {
		view.LastSeenAt = optionalStamp(&m.LastSeenAt)
	}
	if !m.SilentSince.IsZero() {
		view.SilentSince = optionalStamp(&m.SilentSince)
	}
	reading := machineReading(snap, m.Name)
	if reading != nil && m.SilentSince.IsZero() {
		v := nodeMetricsView(reading, outlookOf(q.disks, m.ClusterID, m.Name))
		if q.health != nil {
			v.Health = q.health.View(m.ClusterID, reading, v.Volumes, true)
		}
		v.Status = nodeStatus(&v)
		node, view.Status = &v, v.Status
		if reading.HasRates(metrics.SectionCPU) {
			view.CPUPct = &v.CPU.UsagePct
		}
		if !unavailableSections(reading)[metrics.SectionMemory] {
			view.MemoryPct = &v.Memory.UsagePct
		}
	} else {
		reading = q.registry.LastReading(m)
	}
	if reading == nil {
		return view, node
	}
	view.OS, view.CPUCores, view.MemoryBytes = reading.OS, reading.CPU.Cores, reading.Memory.TotalBytes
	if d := reading.PrimaryVolume(); d != nil && !unavailableSections(reading)[metrics.SectionDisks] {
		used := d.UsagePct
		view.DiskPct = &used
	}
	return view, node
}

// readsOf 要收的各样读不读得了
func readsOf(in *machines.Installed) []model.MachineRead {
	out := []model.MachineRead{}
	if in == nil {
		return out
	}
	add := func(what, path string, state machines.ReadState) {
		if state != "" {
			out = append(out, model.MachineRead{What: what, Path: path, State: model.MachineReadState(state)})
		}
	}
	add(model.MachineReadsTimers, "", in.Timers)
	add(model.MachineReadsLogs, "", in.Logs)
	add(model.MachineReadsDocker, "", in.Docker)
	if in.Docker == machines.ReadOK {
		state := machines.ReadOK
		if in.DockerLogs != machines.DockerWritesFiles {
			state = machines.ReadState(model.MachineReadDriver)
		}
		add(model.MachineReadsContainerLogs, "", state)
	}
	add(model.MachineReadsApps, "", in.Apps)
	for _, f := range in.Files {
		add(model.MachineReadsFile, f.Path, f.State)
	}
	return out
}

func (q *MachineQuery) state(m machines.Machine) model.MachineState {
	switch {
	case m.LastSeenAt.IsZero():
		return model.MachineWaiting
	case !m.SilentSince.IsZero() && m.SometimesOff:
		return model.MachineOff
	case !m.SilentSince.IsZero():
		return model.MachineSilent
	case !q.registry.StationReady(m.ClusterID):
		return model.MachineUnknown
	}
	return model.MachineOK
}

// intake 这个集群现在接不接得了；接不了时说得出为什么
func (q *MachineQuery) intake(clusterID string, snap *cluster.ClusterSnapshot) (model.MachineIntake, error) {
	if q.registry.StationReady(clusterID) {
		return model.MachineIntakeReady, nil
	}
	agents, err := q.store.ListAgents()
	if err != nil {
		return "", err
	}
	for _, a := range agents {
		if a.ClusterID != clusterID || a.Status == agent.StatusOffline {
			continue
		}
		if snap.TelemetryNotInstalled() {
			return model.MachineIntakeNoTelemetry, nil
		}
		return model.MachineIntakeOutdated, nil
	}
	return model.MachineIntakeOffline, nil
}

// machineHardware 不在 K8s 里的机器的硬件。一台一台判：它们彼此没有关系，温度不拿来互相比
func machineHardware(list []metrics.NodeMetrics) model.HardwareFindings {
	out := model.HardwareFindings{Issues: []model.HardwareIssue{}}
	for i := range list {
		issues, checks := hardwareIssues([]model.HardwareRow{buildHardwareRow(&list[i])})
		out.Issues, out.Checks = append(out.Issues, issues...), out.Checks+checks
	}
	sort.SliceStable(out.Issues, func(i, j int) bool {
		return out.Issues[i].Status == model.HardwareCrit && out.Issues[j].Status != model.HardwareCrit
	})
	return out
}

// machineReading 快照里这台机器现在的指标；没有为 nil
func machineReading(snap *cluster.ClusterSnapshot, name string) *metrics.NodeMetrics {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	for i := range snap.OTel.Machines {
		if snap.OTel.Machines[i].NodeName == name {
			return &snap.OTel.Machines[i]
		}
	}
	return nil
}

func stampOf(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func optionalStamp(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := stampOf(*t)
	return &s
}
