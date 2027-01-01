package capacity

import (
	"context"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

type fakeMachines []string

func (f fakeMachines) IsRegistered(_, name string) bool { return slices.Contains(f, name) }

func dailyDisk(node, mount string, total int64, values ...float64) []metrics.NodeDiskDay {
	out := []metrics.NodeDiskDay{}
	for _, p := range days(values...) {
		out = append(out, metrics.NodeDiskDay{Node: node, Mount: mount, Device: "/dev/sda2", Day: p.Day, MaxPct: p.Value, TotalBytes: total})
	}
	return out
}

func keysOf(items []model.CapacityForecast) string {
	keys := make([]string, len(items))
	for i := range items {
		keys[i] = items[i].Key
	}
	slices.Sort(keys)
	return strings.Join(keys, " ")
}

// 外面的机器只预测磁盘，自成一种，按写满算（没有 kubelet 的驱逐线）；集群的节点与合计不受它影响；吊销了的不再列
func TestForecasts_MachineDiskIsItsOwnKind(t *testing.T) {
	daily := &metrics.CapacityDaily{
		Nodes: []metrics.NodeMemoryDay{{Node: "node-a", Day: today.Format(dayLayout), MaxPct: 40, TotalBytes: 8 << 30}, {Node: "machine/backup-01", Day: today.Format(dayLayout), MaxPct: 90, TotalBytes: 4 << 30}},
		Disks: append(dailyDisk("node-a", "/", 100<<30, 40, 40, 40, 40, 40, 40, 40, 40), append(
			dailyDisk("machine/backup-01", "/", 50<<30, 70, 71, 72, 73, 74, 75, 76, 77), dailyDisk("machine/gone", "/", 50<<30, 70, 71, 72, 73, 74, 75, 76, 77)...)...),
	}
	s, _ := newTestService(&fakeAgent{daily: daily}, nil)
	snap := capacitySnapshot()
	snap.OTel = &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{{NodeName: "backup-01", Disks: []metrics.NodeDisk{{MountPoint: "/", TotalBytes: 50 << 30, AvailBytes: 11 << 30, UsagePct: 78}}}}}
	s.snaps = fakeSnap{snap}
	s.SetMachines(fakeMachines{"backup-01"})
	ctx := context.Background()
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	list, err := s.Forecasts(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got := keysOf(list.Items); got != "machine_disk:backup-01 node_disk:node-a node_memory:node-a pod_slots" {
		t.Fatalf("列出来的 %s", got)
	}
	if list.Summary.First == nil || list.Summary.First.Key != "machine_disk:backup-01" {
		t.Errorf("最先用完的 %+v", list.Summary.First)
	}
	for _, it := range list.Items {
		if it.Key != "machine_disk:backup-01" {
			continue
		}
		if it.Kind != model.CapacityKindMachineDisk || it.Subject.Name != "backup-01" || it.Mount != "/" || it.FullPct != 100 || it.NowSource != model.CapacityNowLive || it.NowPct != 78 || it.Eta.State != model.CapacityEtaDays {
			t.Errorf("%+v", it)
		}
	}
	// 没接上登记表时（只有测试里会这样）不猜，照列
	s.SetMachines(nil)
	if list, _ = s.Forecasts(ctx, "c1"); !strings.Contains(keysOf(list.Items), "machine_disk:gone") {
		t.Error("没有登记表时不该拿掉")
	}
}

func volumeDays(name string, capacity int64, values ...float64) []metrics.VolumeDay {
	out := []metrics.VolumeDay{}
	for _, p := range days(values...) {
		out = append(out, metrics.VolumeDay{Namespace: "data", PVC: name, Day: p.Day, MaxUsedBytes: int64(p.Value / 100 * float64(capacity)), CapacityBytes: capacity})
	}
	return out
}

// localVolumes 每个卷由一个 Pod 挂着；source 是卷的来源
func localVolumes(snap *cluster.ClusterSnapshot, node, source string, names ...string) {
	for _, name := range names {
		pv := cluster.PersistentVolume{VolumeSourceType: source}
		pv.Name = "pv-" + name
		pvc := cluster.PersistentVolumeClaim{VolumeName: pv.Name}
		pvc.Namespace, pvc.Name = "data", name
		pod := cluster.Pod{Volumes: []cluster.VolumeSpec{{Type: "PVC", Source: name}}}
		pod.Summary.Namespace, pod.Summary.Name, pod.Summary.NodeName = "data", name+"-0", node
		snap.PersistentVolumes, snap.PersistentVolumeClaims, snap.Pods = append(snap.PersistentVolumes, pv), append(snap.PersistentVolumeClaims, pvc), append(snap.Pods, pod)
	}
}

// K8s 报 local 类型的卷时报的是它所在的整块盘：几个卷与那块盘是同一件事，只列一项；自己有大小的卷照旧各列各的
func TestForecasts_WholeDiskVolumesFoldIntoTheDisk(t *testing.T) {
	rise := []float64{60, 62, 64, 66, 68, 70, 72, 74}
	const root, second = int64(100 << 30), int64(400 << 30)
	daily := &metrics.CapacityDaily{Disks: dailyDisk("node-a", "/", root, rise...)}
	for _, name := range []string{"db", "cache"} {
		daily.Volumes = append(daily.Volumes, volumeDays(name, root, rise...)...) // 在系统盘上
	}
	for _, name := range []string{"media", "archive"} {
		daily.Volumes = append(daily.Volumes, volumeDays(name, second, rise...)...) // 在另一块盘上，那块盘没有单独的一项
	}
	daily.Volumes = append(daily.Volumes, volumeDays("cloud", root, rise...)...) // 自己有大小，恰好与系统盘一样大
	snap := capacitySnapshot()
	localVolumes(snap, "node-a", "Local", "db", "cache", "media", "archive")
	localVolumes(snap, "node-a", "CSI", "cloud")
	s, _ := newTestService(&fakeAgent{daily: daily}, nil)
	s.snaps = fakeSnap{snap}
	ctx := context.Background()
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	list, err := s.Forecasts(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got := keysOf(list.Items); got != "node_disk:node-a pod_slots volume:data:archive volume:data:cloud" {
		t.Fatalf("列出来的 %s", got)
	}
	for _, it := range list.Items {
		want := map[string]string{"node_disk:node-a": "data/cache data/db", "volume:data:archive": "data/archive data/media"}[it.Key]
		if got := strings.Join(it.DiskVolumes, " "); got != want {
			t.Errorf("%s 上的卷 %q，应是 %q", it.Key, got, want)
		}
	}
	// 主控刚启动、还没有快照：认不出哪些是整块盘，照旧都列
	s.snaps = fakeSnap{nil}
	if list, _ = s.Forecasts(ctx, "c1"); len(list.Items) != 7 {
		t.Errorf("没有快照时 %s", keysOf(list.Items))
	}
}
