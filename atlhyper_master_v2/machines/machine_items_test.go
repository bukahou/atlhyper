package machines

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/machines/containers"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

const demoID = "00000000000000000000000000000000000000000000000000000000000000aa"

// 快照里的容器记到对的那一台头上；停了的说得出来，让它不提醒、重启机器各走各的；脚本与容器同名的互不相干
func TestContainers_FromSnapshotToTrouble(t *testing.T) {
	r := newSilenceRig(t, "a", "b")
	seen := func(up bool, stoppedAt time.Time) {
		now := machine.Containers{Machine: "a", At: r.now}
		if up {
			now.SeenAt, now.List = r.now, []machine.Container{{ID: demoID, Name: "backup", UptimeSeconds: 9 * 86400}, {ID: strings.Repeat("b", 64), Name: "redis", UptimeSeconds: 9 * 86400}}
		} else {
			now.SeenAt, now.List = r.now, []machine.Container{{ID: strings.Repeat("b", 64), Name: "redis", UptimeSeconds: 9 * 86400}}
			now.Stopped = []machine.StoppedContainer{{ID: demoID, ChangedAt: stoppedAt}}
		}
		script := machine.Script{Machine: "a", Kind: machine.ScriptCron, Name: "backup", User: "root", At: r.now, Runs: []machine.ScriptRun{{Start: r.now, Result: machine.RunOK}}}
		r.s.EnrichSnapshot("c1", &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MachineContainers: []machine.Containers{now}, MachineScripts: []machine.Script{script}, Machines: []metrics.NodeMetrics{},
			MachineLogDrops: []machine.LogDrop{{Machine: "a", Lines: 7}}}})
	}
	seen(true, time.Time{})
	a, _ := r.s.Get(r.ids["a"])
	b, _ := r.s.Get(r.ids["b"])
	if list, _, fresh := r.s.Containers(a); len(list) != 2 || !fresh {
		t.Fatalf("a：%+v", list)
	}
	if list, _, fresh := r.s.Containers(b); len(list) != 0 || fresh {
		t.Errorf("b：%+v", list)
	}
	if d := r.s.LogDrop(a); d == nil || d.Lines != 7 || r.s.LogDrop(b) != nil {
		t.Errorf("没有存下来的日志：%+v", d)
	}
	stoppedAt := r.now
	for range 7 {
		r.now = r.now.Add(time.Minute)
		seen(false, stoppedAt)
	}
	troubles := func() string {
		var out []string
		for _, one := range r.s.MachineTroubles().All() {
			out = append(out, strings.Join([]string{one.Detector, one.ClusterID, one.Kind, one.Target}, " "))
		}
		return strings.Join(out, "\n")
	}
	if got := troubles(); got != "machine_container_stopped c1 machine_container a/backup" {
		t.Fatalf("现在的事 %q", got)
	}
	if over, known := r.s.MachineTroubles().Over(aiops.DetectorScriptFailed, "c1", "a/backup"); over != "" || !known {
		t.Errorf("同名的脚本好好的：%q %v", over, known)
	}
	if _, err := r.s.SetItemQuiet(t.Context(), a.ID, database.MachineItemRef{Kind: containers.Kind, Name: "backup"}, true); err != nil {
		t.Fatal(err)
	}
	if over, known := r.s.MachineTroubles().Over(aiops.DetectorContainerStopped, "c1", "a/backup"); troubles() != "" || over != aiops.ItemOverQuiet || !known {
		t.Errorf("让它不提醒之后：%q，%q %v", troubles(), over, known)
	}
	if scripts := r.s.Scripts(t.Context(), a); len(scripts) != 1 || scripts[0].Quiet {
		t.Errorf("脚本也跟着不提醒了：%+v", scripts)
	}
	if _, err := r.s.SetItemQuiet(t.Context(), a.ID, database.MachineItemRef{Kind: containers.Kind, Name: "nobody"}, true); err == nil {
		t.Error("没有这一个也说改好了")
	}
	if _, err := r.s.Revoke(t.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
	if list, _, _ := r.s.Containers(a); len(list) != 0 {
		t.Error("吊销之后还留着")
	}
	if over, known := r.s.MachineTroubles().Over(aiops.DetectorContainerStopped, "c1", "a/backup"); over != aiops.ItemOverGone || !known {
		t.Errorf("机器拿掉之后：%q %v", over, known)
	}
}
