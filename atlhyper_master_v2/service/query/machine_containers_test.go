package query

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/atlhyper_master_v2/machines/containers"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/model_v3/machine"
)

func (f *fakeRegistry) Containers(machines.Machine) ([]containers.Container, time.Time, bool) {
	return f.containers, f.dockerAt, f.dockerFresh
}
func (f *fakeRegistry) AppDrops(machines.Machine) []machine.AppDrop { return nil }
func (f *fakeRegistry) LogDrop(machines.Machine) *machine.LogDrop   { return f.logDrop }

func dockerContainer(name string, now containers.State, stopped *containers.Stopped) containers.Container {
	cpu := 50.0
	return containers.Container{Now: now, Entry: items.Entry[containers.Record]{Ref: items.Ref{Name: name, Kind: containers.Kind}, State: containers.Record{Stopped: stopped,
		Last: machine.Container{Name: name, Image: "shop/web:2", Project: "shop", CPUPct: &cpu, MemoryBytes: 182 << 20, Restarts: 2, UptimeSeconds: 3600}}}}
}

// 算出了事的在前，别的停着的在后；停着的不写 CPU 与内存；CPU 按整台机器算
func TestDockerView(t *testing.T) {
	quiet := dockerContainer("quiet", containers.Halted, &containers.Stopped{At: machineNow, Settled: true})
	quiet.Quiet = true
	f := &fakeRegistry{dockerAt: machineNow, dockerFresh: true, containers: []containers.Container{
		dockerContainer("a-job", containers.Halted, &containers.Stopped{At: machineNow, Settled: true, Why: containers.WhyShort}),
		quiet,
		dockerContainer("redis", containers.Running, nil),
		dockerContainer("web", containers.Halted, &containers.Stopped{At: machineNow, Settled: true}),
	}}
	views, counts, state := (&MachineQuery{registry: f}).dockerView(machines.Machine{}, 4)
	var names []string
	for _, v := range views {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"web", "redis", "a-job", "quiet"}) || *counts != (model.MachineContainerCounts{Running: 1, Stopped: 3, Alerting: 1}) || state != model.MachineDockerOK {
		t.Errorf("%v %+v %s", names, counts, state)
	}
	share, memory, uptime, at := 12.5, int64(182<<20), int64(3600), "2026-12-29T06:00:00Z"
	if want := (model.MachineContainer{Name: "redis", Image: "shop/web:2", Project: "shop", State: model.ContainerRunning, UptimeSeconds: &uptime, CPUPct: &share, MemoryBytes: &memory, Restarts: 2}); !reflect.DeepEqual(views[1], want) {
		t.Errorf("在跑的 %+v", views[1])
	}
	if want := (model.MachineContainer{Name: "web", Image: "shop/web:2", Project: "shop", State: model.ContainerStopped, StoppedAt: &at, Restarts: 2, Alerting: true}); !reflect.DeepEqual(views[0], want) {
		t.Errorf("停了的 %+v", views[0])
	}
	if views[2].WhyQuiet != "short" || views[2].Alerting || views[3].Alerting || !views[3].Quiet {
		t.Errorf("不提醒的 %+v %+v", views[2], views[3])
	}
	// 不知道几个核时不写占了多少；一次都没有看到过的不写几个
	if views, _, _ := (&MachineQuery{registry: f}).dockerView(machines.Machine{}, 0); views[1].CPUPct != nil {
		t.Errorf("%v", *views[1].CPUPct)
	}
	if views, counts, _ := (&MachineQuery{registry: &fakeRegistry{}}).dockerView(machines.Machine{}, 4); views == nil || counts != nil {
		t.Errorf("%v %v", views, counts)
	}
}

func TestDockerState(t *testing.T) {
	with := func(docker machines.ReadState) *machines.Installed { return &machines.Installed{Docker: docker} }
	wanted := machines.Collect{Docker: true}
	for name, tc := range map[string]struct {
		m     machines.Machine
		at    time.Time
		fresh bool
		want  model.MachineDockerState
	}{
		"有读数":                  {machines.Machine{Collect: wanted}, machineNow, true, model.MachineDockerOK},
		"没有选要收":                {machines.Machine{}, time.Time{}, false, model.MachineDockerOff},
		"还没有装过":                {machines.Machine{Collect: wanted}, time.Time{}, false, model.MachineDockerWaiting},
		"装了，还没有看到过":            {machines.Machine{Collect: wanted, Installed: with(machines.ReadOK)}, time.Time{}, false, model.MachineDockerWaiting},
		"那时没有 Docker":          {machines.Machine{Collect: wanted, Installed: with(machines.ReadMissing)}, time.Time{}, false, model.MachineDockerMissing},
		"用不了 Docker 的套接字":      {machines.Machine{Collect: wanted, Installed: with(machines.ReadDenied)}, time.Time{}, false, model.MachineDockerDenied},
		"Docker 停了":            {machines.Machine{Collect: wanted, Installed: with(machines.ReadOK)}, machineNow, false, model.MachineDockerGone},
		"整台没有声音，不说是 Docker 停了": {machines.Machine{Collect: wanted, Installed: with(machines.ReadOK), SilentSince: machineNow}, machineNow, false, model.MachineDockerWaiting},
		"改成不收之后又跑过命令":          {machines.Machine{}, machineNow, true, model.MachineDockerOK},
	} {
		if got := dockerState(tc.m, tc.at, tc.fresh); got != tc.want {
			t.Errorf("%s：%s，要 %s", name, got, tc.want)
		}
	}
}

func TestLogDropView(t *testing.T) {
	if logDropView(nil) != nil || logDropView(&machine.LogDrop{}) != nil {
		t.Error("没有丢的也写了")
	}
	if got := logDropView(&machine.LogDrop{Lines: 3, Bytes: 9, LastAt: machineNow}); got == nil || *got != (model.MachineLogDrop{Lines: 3, Bytes: 9, LastAt: "2026-12-29T06:00:00Z", BytesPerMinute: 1 << 20}) {
		t.Errorf("%+v", got)
	}
}
