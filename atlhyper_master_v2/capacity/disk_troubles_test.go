package capacity

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

func nobodyTold(string, string) bool { return false }

func troublesOf(s *Service, told func(string, string) bool) string {
	var out []string
	for _, t := range s.DiskTroubles(told).All() {
		out = append(out, fmt.Sprintf("%s %s", t.Target, t.Severity))
	}
	slices.Sort(out)
	return strings.Join(out, "，")
}

// 哪些盘要说：数据盘看多久会满与还剩多少，外面的机器的系统盘到 90% 才说，节点的系统盘不归这里
func TestDiskTroubles(t *testing.T) {
	days := append(onDevice("/dev/sda2", dailyDisk("node-1", "/", tib, 97)), onDevice("/dev/sdb1", dailyDisk("node-1", "/grow", tib, 50, 52, 54, 56, 58, 60, 62, 64))...)
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{Disks: days}}, nil)
	s.SetMachines(fakeMachines{"nas-1", "nas-2"})
	if err := s.Refresh(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	host := func(name string, disks ...metrics.NodeDisk) metrics.NodeMetrics {
		return metrics.NodeMetrics{NodeName: name, Disks: disks}
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{host("node-1",
		mounted("/dev/sda2", "/", tib, 97), mounted("/dev/sdb1", "/grow", tib, 64), mounted("/dev/sdc1", "/srv/hdd", 8*tib, 82.5), mounted("/dev/sdc1", "/media/alice/DATA", 8*tib, 82.5),
		mounted("/dev/sdd1", "/full", tib, 99), mounted("/dev/sdd1", "/also/full", tib, 99), mounted("/dev/sde1", "/var/lib/containerd", tib, 91), mounted("/dev/sda1", "/boot/efi", tib>>10, 99))},
		Machines: []metrics.NodeMetrics{host("nas-1", mounted("/dev/sda2", "/", tib, 91), mounted("/dev/sdb1", "/data", tib, 96)), host("nas-2", mounted("/dev/sda2", "/", tib, 89)),
			host("removed", mounted("/dev/sda2", "/", tib, 99))}}}
	s.snaps = fakeSnap{snap}
	const want = "nas-1/ high，nas-1/data medium，node-1/full high，node-1/grow medium，node-1/var/lib/containerd high"
	if got := troublesOf(s, nobodyTold); got != want {
		t.Errorf("得到 %s\n应为 %s", got, want)
	}
	for _, one := range s.DiskTroubles(nobodyTold).All() {
		if d := one.Disk; one.Target == "node-1/grow" && (d.Days == nil || *d.Days != 18 || d.Outside || d.Mount != "/grow") || one.Target == "nas-1/data" && (!d.Outside || d.LeftBytes <= 0) {
			t.Errorf("%+v", d)
		}
	}
	// 指标断了，送来的一直是旧的：不判
	snap.OTel.MetricsNodes[0].Timestamp = s.now().Add(-10 * time.Minute)
	if got := troublesOf(s, nobodyTold); strings.Contains(got, "node-1") {
		t.Errorf("旧读数不判：%s", got)
	}
}

// 说过的接着用原来的名字；好得多了才算好；拔走了、机器没有了的写明不是腾出来的，看不到读数时说不出
func TestDiskTroubles_AlreadyTold(t *testing.T) {
	s, _ := newTestService(&fakeAgent{fail: true}, nil)
	at := func(pct float64, mounts ...string) {
		disks := []metrics.NodeDisk{mounted("/dev/sda2", "/", tib, 40)}
		for _, m := range mounts {
			disks = append(disks, mounted("/dev/sdb1", m, tib, pct))
		}
		s.snaps = fakeSnap{nodeWith(disks...)}
	}
	told := func(_, target string) bool { return target == "node-1/media/alice/DATA" }
	at(96, "/media/alice/DATA", "/srv/hdd")
	if got := troublesOf(s, told); got != "node-1/media/alice/DATA medium" {
		t.Errorf("又多挂了一处更短的：%s", got)
	}
	at(94, "/media/alice/DATA")
	if got := troublesOf(s, nobodyTold); got != "" {
		t.Errorf("还剩 6%% 不说：%s", got)
	}
	if got := troublesOf(s, told); got == "" {
		t.Error("说过的，还剩 6% 还不算好")
	}
	at(92, "/media/alice/DATA")
	if got := troublesOf(s, told); got != "" {
		t.Errorf("还剩 8%% 算好了：%s", got)
	}
	over := func() string {
		why, known := s.DiskTroubles(told).Over(aiops.DetectorDiskFilling, "c1", "node-1/media/alice/DATA")
		return fmt.Sprintf("%q %v", why, known)
	}
	if got := over(); got != `"" true` {
		t.Errorf("好了：%s", got)
	}
	at(0)
	if got := over(); got != `"gone" true` {
		t.Errorf("拔走了：%s", got)
	}
	s.snaps = fakeSnap{&cluster.ClusterSnapshot{Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1"}}}, OTel: &cluster.OTelSnapshot{}}}
	if got := over(); got != `"" false` {
		t.Errorf("节点还在、没有读数：%s", got)
	}
	s.snaps = fakeSnap{&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}}
	if got := over(); got != `"gone" true` {
		t.Errorf("节点没有了：%s", got)
	}
	s.snaps = fakeSnap{}
	if got := over(); got != `"" false` {
		t.Errorf("没有快照：%s", got)
	}
}

type offlineCluster struct{}

func (offlineCluster) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOffline}}, nil
}

// 集群离线了：快照是旧的，不开新的，说过的也不当成好了
func TestDiskTroubles_ClusterOffline(t *testing.T) {
	s, _ := newTestService(&fakeAgent{fail: true}, nil)
	s.snaps = fakeSnap{nodeWith(mounted("/dev/sda2", "/", tib, 40), mounted("/dev/sdb1", "/data", tib, 99))}
	if got := troublesOf(s, nobodyTold); got != "node-1/data high" {
		t.Fatalf("在线：%s", got)
	}
	s.clusters = offlineCluster{}
	round := s.DiskTroubles(nobodyTold)
	if _, known := round.Over(aiops.DetectorDiskFilling, "c1", "node-1/data"); len(round.All()) != 0 || known {
		t.Errorf("离线：%+v，说得出怎样 = %v", round.All(), known)
	}
}

// 盘没有了、过期的预测删掉之后，问它哪天满也不再用旧的
func TestRefresh_DroppedDiskIsForgotten(t *testing.T) {
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{}}, nil)
	ctx := context.Background()
	const key = "node_data_disk:node-1:/old"
	if err := s.save(ctx, "c1", kindForecast, key, today, model.CapacityForecastDetail{Item: model.CapacityForecast{Key: key, Kind: model.CapacityKindNodeDataDisk, Subject: model.CapacitySubject{Name: "node-1"}, Mount: "/old"},
		History: []model.CapacityPoint{{Day: today.AddDate(0, 0, -12).Format(dayLayout), Value: 40}}}); err != nil {
		t.Fatal(err)
	}
	if n := len(s.knownDisks(ctx, "c1")); n != 1 {
		t.Fatalf("存着 %d 块", n)
	}
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if n := len(s.knownDisks(ctx, "c1")); n != 0 {
		t.Errorf("删掉之后还记着 %d 块", n)
	}
}
