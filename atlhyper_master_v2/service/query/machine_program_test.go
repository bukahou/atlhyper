package query

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/atlhyper_master_v2/machines/updates"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// 各台装的是哪一版、更新到哪一步了；列表上数得出能换几台、在换几台、停在哪几台
func TestListMachines_Programs(t *testing.T) {
	in := &machines.Installed{Program: "v1"}
	registry := &fakeRegistry{ready: true, auto: true, stopped: []string{"3"}, carried: machines.Carried{Version: "v2", Built: machineNow, Signed: true},
		machines: []machines.Machine{{ID: "1", Name: "idle", Installed: in}, {ID: "2", Name: "queued", Installed: in}, {ID: "3", Name: "failed", Installed: in}, {ID: "4", Name: "old"}, {ID: "5", Name: "working", Installed: in}},
		updates: map[string]updates.Update{
			"2": {Version: "v2", From: "v1", Phase: updates.Queued, AskedAt: machineNow, PhaseAt: machineNow},
			"3": {Version: "v2", From: "v1", By: "alice", Phase: updates.Failed, Reason: machine.ReasonExited, AskedAt: machineNow, PhaseAt: machineNow.Add(time.Minute)},
			"5": {Version: "v2", Phase: updates.Replacing},
		}}
	q := NewMachineQuery(&machineStore{snap: &cluster.ClusterSnapshot{}, status: agent.StatusOnline}, MachineDeps{Registry: registry})
	list, err := q.ListMachines(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	built := stampOf(machineNow)
	if want := (model.MachineUpdates{Carried: "v2", Signed: true, BuiltAt: &built, Auto: true, Updatable: 2, Running: 2, StoppedBy: []string{"failed"}}); !reflect.DeepEqual(list.Updates, want) {
		t.Errorf("%+v", list.Updates)
	}
	for i, can := range []bool{true, false, true, false, false} { // 在排、在换的不能再点；没有换成的可以
		if got := list.Machines[i].Program.CanUpdate; got != can {
			t.Errorf("%s 点得了：%v", list.Machines[i].Name, got)
		}
	}
	if was, can := list.Machines[3].RerunCommand, list.Machines[0].RerunCommand; was != "" || can != "sudo rerun v1" { // 给哪一条由 machines 定，这里照样交出去
		t.Errorf("再跑一次的命令：%q %q", was, can)
	}
	if got := list.Machines[3].Program; got != (model.MachineProgram{State: "unknown"}) {
		t.Errorf("没有说过装的是哪一版：%+v", got)
	}
	if got := list.Machines[2].Program; got.Version != "v1" || *got.Update != (model.MachineUpdate{Version: "v2", From: "v1", Phase: "failed", Reason: "exited", By: "alice", AskedAt: built, PhaseAt: stampOf(machineNow.Add(time.Minute))}) {
		t.Errorf("%+v %+v", got, got.Update)
	}
	if !list.Machines[1].Program.Update.Auto || list.Machines[2].Program.Update.Auto {
		t.Error("是不是自动的说反了")
	}
}
