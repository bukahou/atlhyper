package capacity

import (
	"context"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

const (
	hdd = "/srv/hdd"
	tib = int64(1) << 40
)

func onDevice(device string, rows []metrics.NodeDiskDay) []metrics.NodeDiskDay {
	for i := range rows {
		rows[i].Device, rows[i].FSType = device, "ext4"
	}
	return rows
}

func nodeWith(disks ...metrics.NodeDisk) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{{NodeName: "node-1", Disks: disks}}}}
}

func mounted(device, mount string, total int64, pct float64) metrics.NodeDisk {
	return metrics.NodeDisk{Device: device, MountPoint: mount, FSType: "ext4", TotalBytes: total, AvailBytes: total - int64(pct/100*float64(total)), UsagePct: pct}
}

// 每块盘各一项：挂在几处的只算一次，启动分区不算；系统盘的键不变
func TestCollectDaily_EveryDisk(t *testing.T) {
	days := onDevice("/dev/sda2", dailyDisk("node-1", "/", tib, 40, 41))
	days = append(days, onDevice("/dev/sda2", dailyDisk("node-1", "/srv/ssd", tib, 40, 41))...)
	days = append(days, onDevice("/dev/sda1", dailyDisk("node-1", "/boot/efi", tib>>10, 10, 10))...)
	days = append(days, onDevice("/dev/sdb1", dailyDisk("node-1", "/media/alice/DATA", 8*tib, 80, 82))...)
	days = append(days, onDevice("/dev/sdb1", dailyDisk("node-1", hdd, 8*tib, 80, 82))...)
	days = append(days, onDevice("/dev/sdc1", dailyDisk("node-1", "/var/lib/containerd", tib, 50, 51))...)
	days = append(days, onDevice("/dev/sda2", dailyDisk("machine/nas-1", "/", tib, 40, 41))...)
	days = append(days, onDevice("/dev/sdb1", dailyDisk("machine/nas-1", "/data", tib, 40, 41))...)
	fresh := map[string]freshEntry{}
	collectDaily(fresh, &metrics.CapacityDaily{Disks: days}, nil)
	want := map[string]string{"node_disk:node-1": "/", "node_disk:node-1:/var/lib/containerd": "/var/lib/containerd", "node_data_disk:node-1:/srv/hdd": hdd,
		"machine_disk:nas-1": "/", "machine_data_disk:nas-1:/data": "/data"}
	if len(fresh) != len(want) {
		t.Errorf("共 %d 项：%+v", len(fresh), fresh)
	}
	for key, mount := range want {
		if e, ok := fresh[key]; !ok || e.item.Mount != mount || len(e.points) != 2 {
			t.Errorf("%s：%+v", key, e)
		}
	}
	if e := fresh["node_data_disk:node-1:/srv/hdd"]; e.points[1].Value != 82 || e.item.CapacityBytes != 8*tib {
		t.Errorf("最后一天在最后：%+v", e)
	}
}

// 又多挂了一处更短的，名字变了，还是同一项：攒下的历史不断
func TestRefresh_DataDiskKeepsHistoryWhenNamedDifferently(t *testing.T) {
	agent := &fakeAgent{daily: &metrics.CapacityDaily{Disks: onDevice("/dev/sdb1", dailyDisk("node-1", "/media/alice/DATA", 8*tib, 70, 71, 72, 73, 74, 75, 76, 77))}}
	agent.daily.Disks = append(agent.daily.Disks, onDevice("/dev/sda2", dailyDisk("node-1", "/", tib, 40))...)
	s, repo := newTestService(agent, nil)
	ctx := context.Background()
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	const key = "node_data_disk:node-1:/media/alice/DATA"
	agent.daily.Disks = append(agent.daily.Disks, onDevice("/dev/sdb1", dailyDisk("node-1", hdd, 8*tib, 78))...)
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	d, err := s.ForecastDetail(ctx, "c1", key)
	if err != nil || d.Item.Mount != hdd || len(d.History) != 8 {
		t.Fatalf("%v %+v", err, d)
	}
	if _, ok := repo.rows["c1|forecast|node_data_disk:node-1:/srv/hdd"]; ok {
		t.Error("另开了一项")
	}
}

// 数据盘按写满算，不按 90%：告警线是还剩 5%；用了 88% 不动的不标，几天内会满的标
func TestForecastOf_DataDisk(t *testing.T) {
	p := model.DefaultCapacityParams()
	item := model.CapacityForecast{Key: "node_data_disk:node-1:/data", Kind: model.CapacityKindNodeDataDisk, Mount: "/data"}
	still := forecastOf(item, series(10, 88, 0, 0), today, p, nil)
	if still.Item.FullPct != 100 || still.AlertLine != 95 || still.Item.Tone != "" || still.Item.Eta.State != model.CapacityEtaNever {
		t.Errorf("用了 88%% 不动：%+v", still.Item)
	}
	if d := forecastOf(item, series(10, 96, 0, 0), today, p, nil); d.Item.Tone != "warn" {
		t.Errorf("只剩 4%%：%+v", d.Item)
	}
	growing := forecastOf(item, series(10, 50, 2, 0), today, p, nil) // 每天涨 2，现在 68
	if growing.Item.Eta.State != model.CapacityEtaDays || *growing.Item.Eta.Days != 16 || growing.Item.Tone != "warn" {
		t.Errorf("照现在的速度 16 天：%+v", growing.Item)
	}
}

// 涨上去、清掉，来回过两次的盘：没有超过清掉之前的最高处时不照这几天的涨速说快满了；人清过一次的照说
func TestForecastOf_DataDiskClimbsAndDrops(t *testing.T) {
	p := model.DefaultCapacityParams()
	item := model.CapacityForecast{Key: "node_data_disk:node-1:/backup", Kind: model.CapacityKindNodeDataDisk, Mount: "/backup"}
	points := func(values ...float64) []model.CapacityPoint {
		out := make([]model.CapacityPoint, len(values))
		for i, v := range values {
			out[i] = model.CapacityPoint{Day: today.AddDate(0, 0, i-len(values)+1).Format(dayLayout), Value: v}
		}
		return out
	}
	weekly := forecastOf(item, points(60, 64, 68, 72, 76, 80, 84, 60, 64, 68, 72, 76, 80, 84, 60, 64, 68, 72, 76), today, p, nil)
	if weekly.Item.Tone != "" {
		t.Errorf("每周清一次的备份盘不说快满了：%+v", weekly.Item)
	}
	once := forecastOf(item, points(60, 64, 68, 72, 76, 80, 84, 60, 64, 68, 72, 76), today, p, nil)
	if once.Item.Tone != "crit" || *once.Item.Eta.Days != 6 {
		t.Errorf("只清过一次的照涨速说：%+v", once.Item)
	}
}

// 节点页、检测问的与容量页是同一个数；现在用了多少按这一刻的
func TestDiskOutlook(t *testing.T) {
	days := onDevice("/dev/sdb1", dailyDisk("node-1", hdd, 8*tib, 50, 52, 54, 56, 58, 60, 62, 64))
	days = append(days, onDevice("/dev/sda2", dailyDisk("node-1", "/", tib, 40, 41, 42, 43, 44, 45, 46, 47))...)
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{Disks: days}}, nil)
	snap := nodeWith(mounted("/dev/sda2", "/", tib, 47), mounted("/dev/sdb1", hdd, 8*tib, 64), mounted("/dev/sdb1", "/media/alice/DATA", 8*tib, 64), mounted("/dev/sdd1", "/media/usb", tib, 10))
	s.snaps = fakeSnap{snap}
	volumes := snap.OTel.MetricsNodes[0].Volumes()
	outlook := func(mount string) model.DiskOutlook {
		for i := range volumes {
			if volumes[i].Has(mount) {
				return s.DiskOutlook("c1", "node-1", &volumes[i])
			}
		}
		t.Fatalf("没有 %s", mount)
		return model.DiskOutlook{}
	}
	if o := outlook(hdd); o.State != model.CapacityEtaInsufficient {
		t.Errorf("还没算过：%+v", o)
	}
	if err := s.Refresh(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	if o := outlook("/media/alice/DATA"); o.Days == nil || *o.Days != 18 || o.FullAt != today.AddDate(0, 0, 18).Format(dayLayout) {
		t.Errorf("数据盘 18 天后满：%+v", o)
	}
	if o := outlook("/"); o.Days == nil || *o.Days != 43 { // 系统盘按 90% 算满
		t.Errorf("系统盘：%+v", o)
	}
	if o := outlook("/media/usb"); o.Days != nil {
		t.Errorf("没有历史的盘：%+v", o)
	}
	// 拔走的盘不再列，也不当成出事；插回来照旧
	list, _ := s.Forecasts(context.Background(), "c1")
	s.snaps = fakeSnap{nodeWith(mounted("/dev/sda2", "/", tib, 47))}
	gone, _ := s.Forecasts(context.Background(), "c1")
	if len(list.Items) != 2 || len(gone.Items) != 1 || gone.Items[0].Mount != "/" {
		t.Errorf("插着时 %v，拔走后 %v", keysOf(list.Items), keysOf(gone.Items))
	}
}

// 一块盘挂了几处、存着的预测对得上不止一项（以前按另一处记过）：每次都取同一项，页面上的「几天满」不来回跳
func TestDiskOutlook_SameForecastEveryTime(t *testing.T) {
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{}}, nil)
	rows := map[string]model.CapacityForecastDetail{}
	for mount, perDay := range map[string]float64{hdd: 2, "/media/alice/DATA": 1} {
		item := model.CapacityForecast{Key: "node_data_disk:node-1:" + mount, Kind: model.CapacityKindNodeDataDisk, Mount: mount}
		item.Subject.Name = "node-1"
		rows[item.Key] = forecastOf(item, series(10, 50, perDay, 0), today, model.DefaultCapacityParams(), nil)
	}
	s.disks.rows = map[string]map[string]model.CapacityForecastDetail{"c1": rows}
	volumes := nodeWith(mounted("/dev/sda2", "/", tib, 47), mounted("/dev/sdb1", hdd, 8*tib, 60), mounted("/dev/sdb1", "/media/alice/DATA", 8*tib, 60)).OTel.MetricsNodes[0].Volumes()
	at := slices.IndexFunc(volumes, func(v metrics.DiskVolume) bool { return v.Has(hdd) && v.Has("/media/alice/DATA") })
	if at < 0 {
		t.Fatalf("同一块盘挂在两处：%+v", volumes)
	}
	first := s.DiskOutlook("c1", "node-1", &volumes[at])
	if first.Days == nil || *first.Days < 30 { // 键排在前面的是 /media/alice/DATA：每天涨 1、还差 40；另一项每天涨 2，二十来天就满
		t.Fatalf("应取键排在前面的那一项：%+v", first)
	}
	for range 50 {
		if o := s.DiskOutlook("c1", "node-1", &volumes[at]); *o.Days != *first.Days {
			t.Fatalf("这一次取了另一项：%v 天，上一次 %v 天", *o.Days, *first.Days)
		}
	}
}
