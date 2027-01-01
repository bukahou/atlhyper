package alertcond

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	"AtlHyper/model/metrics"
)

func pvcSnap() *cluster.ClusterSnapshot {
	snap := snapWith(1)
	snap.OTel.VolumesNow = []metrics.VolumeUsageNow{
		{Namespace: "data", PVC: "data-db-0", UsedBytes: 90, CapacityBytes: 100},
		{Namespace: "data", PVC: "cache", UsedBytes: 10, CapacityBytes: 100},
		{Namespace: "other", PVC: "x", UsedBytes: 99, CapacityBytes: 100},
		{Namespace: "data", PVC: "unknown-size", UsedBytes: 5},
	}
	snap.Pods[0].Volumes = []cluster.VolumeSpec{{Name: "data", Type: "PVC", Source: "data-db-0"}}
	return snap
}

func pvcInput(name string, threshold float64) model.ConditionInput {
	return model.ConditionInput{ClusterID: "c1", Name: "数据盘", Source: model.ConditionSourceMetric,
		Target: model.ConditionTarget{Kind: model.ConditionTargetPVC, Namespace: "data", Name: name}, Metric: "pvc.usage_pct",
		Op: model.ConditionOpAbove, Threshold: ptr(threshold), ForSeconds: ptr(0), Severity: severity.High, Enabled: ptr(true)}
}

// 沿用着上一份的用量照样显示，不算新证据（不推进计时，也不据此认好了）
func TestPVCReadings_ReusedIsNotNew(t *testing.T) {
	snap := pvcSnap()
	for _, reused := range []bool{false, true} {
		if reused {
			snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalVolumes, LastSuccessAt: time.Now()}}
		}
		for _, r := range readings(snap, model.ConditionTarget{Kind: model.ConditionTargetPVC, Namespace: "data"}, "pvc.usage_pct") {
			if r.notNew != reused {
				t.Errorf("沿用着上一份 %v：%s 的 notNew 是 %v", reused, r.entityKey, r.notNew)
			}
		}
	}
}

// 存储卷用量：按命名空间（+ PVC 名）筛；容量不知道的不算；挂在 Pod 上的读数落在那个 Pod（事件主体随之是它的工作负载），没挂的落在 PVC 自身
func TestPVCReadings(t *testing.T) {
	snap := pvcSnap()
	rs := readings(snap, model.ConditionTarget{Kind: model.ConditionTargetPVC, Namespace: "data"}, "pvc.usage_pct")
	if len(rs) != 2 {
		t.Fatalf("命名空间里两个（容量不知道的不算）：%+v", rs)
	}
	byName := map[string]reading{}
	for _, r := range rs {
		byName[r.entityKey] = r
	}
	if r, ok := byName["data/pod/db-7f-a"]; !ok || r.value != 90 || r.kind != "pod" {
		t.Errorf("挂在 Pod 上的落在 Pod：%+v", rs)
	}
	if r, ok := byName["data/pvc/cache"]; !ok || r.value != 10 || r.kind != "pvc" {
		t.Errorf("没挂的落在 PVC 自身：%+v", rs)
	}
	if rs := readings(snap, model.ConditionTarget{Kind: model.ConditionTargetPVC, Namespace: "data", Name: "cache"}, "pvc.usage_pct"); len(rs) != 1 || rs[0].value != 10 {
		t.Errorf("给了名字只看它：%+v", rs)
	}
}

func TestService_PVCCondition(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = pvcSnap()
	ctx := context.Background()
	c, err := h.svc.Create(ctx, pvcInput("", 80), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Current == nil || c.Current.Value != 90 || !c.Current.Breached || c.Current.Matched != 2 {
		t.Errorf("现在一列：%+v", c.Current)
	}
	h.advance(30 * time.Second)
	want := subject.ResolveSubjects(h.snaps.snap)["data/pod/db-7f-a"]
	if len(h.sink.risks) == 0 || want == "" || h.sink.risks[0].SubjectKey != want {
		t.Errorf("事件主体是挂这个卷的工作负载 %q：%+v", want, h.sink.risks)
	}
	in := pvcInput("", 80)
	in.Target.Namespace = ""
	if _, err := h.svc.Create(ctx, in, "alice"); !errors.Is(err, model.ErrConditionInvalid) {
		t.Errorf("存储卷要给命名空间：%v", err)
	}
}

// 回放：经 Agent 取 7 天、每 30 分钟一格的用量，各 PVC 一串，用同一个判断函数
func TestPreview_PVC(t *testing.T) {
	h := newHarness(t)
	t0 := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	cmds := &fakeCmds{outputs: map[string]any{command.ActionQueryMetrics: []metrics.VolumeSeries{
		{Namespace: "data", PVC: "data-db-0", Points: []metrics.VolumePoint{{At: t0, UsedBytes: 70, CapacityBytes: 100}, {At: t0.Add(30 * time.Minute), UsedBytes: 85, CapacityBytes: 100}}},
		{Namespace: "data", PVC: "cache", Points: []metrics.VolumePoint{{At: t0, UsedBytes: 90, CapacityBytes: 100}, {At: t0.Add(30 * time.Minute), UsedBytes: 1, CapacityBytes: 0}}},
	}}}
	h.svc.SetHistory(cmds, time.Second)
	p, err := h.svc.Preview(context.Background(), pvcInput("", 80))
	if err != nil || !p.Supported || p.StepSeconds != 1800 || p.EvaluatedPoints != 2 || p.FireCount != 1 || p.Fires[0].DurationSeconds != 3600 {
		t.Fatalf("两个 PVC 合在一起判（同一格任一过线就算）：%+v %v", p, err)
	}
	got := cmds.params[0]
	if got["sub_action"] != command.MetricsVolumeSeries || got["namespace"] != "data" || got["step_seconds"] != float64(1800) && got["step_seconds"] != 1800 {
		t.Errorf("查询参数：%v", got)
	}
}

// K8s 报 local 类型的卷时报的是整块盘：同一块盘上的几个说的是同一件事，按命名空间看时只算一个；点名看的那一个照判
func TestPVCReadings_VolumesOnTheSameDisk(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	add := func(name, source, node string, used int64) {
		pv, pvc, pod := cluster.PersistentVolume{VolumeSourceType: source}, cluster.PersistentVolumeClaim{VolumeName: "pv-" + name}, cluster.Pod{Volumes: []cluster.VolumeSpec{{Type: "PVC", Source: name}}}
		pv.Name, pvc.Namespace, pvc.Name = "pv-"+name, "data", name
		pod.Summary.Namespace, pod.Summary.Name, pod.Summary.NodeName = "data", name+"-0", node
		snap.PersistentVolumes, snap.PersistentVolumeClaims, snap.Pods = append(snap.PersistentVolumes, pv), append(snap.PersistentVolumeClaims, pvc), append(snap.Pods, pod)
		snap.OTel.VolumesNow = append(snap.OTel.VolumesNow, metrics.VolumeUsageNow{Namespace: "data", PVC: name, UsedBytes: used, CapacityBytes: 100})
	}
	add("a", cluster.VolumeSourceLocal, "node-1", 91)
	add("b", cluster.VolumeSourceLocal, "node-1", 91)
	add("c", cluster.VolumeSourceLocal, "node-2", 92)
	add("d", "CSI", "node-1", 93)
	names := func(target string) string {
		got := []string{}
		for _, r := range pvcReadings(snap, model.ConditionTarget{Kind: model.ConditionTargetPVC, Namespace: "data", Name: target}, "pvc.usage_pct") {
			got = append(got, r.name)
		}
		return strings.Join(got, " ")
	}
	if got := names(""); got != "a-0 c-0 d-0" {
		t.Errorf("按命名空间看：%s", got)
	}
	if got := names("b"); got != "b-0" {
		t.Errorf("点名看：%s", got)
	}
}
