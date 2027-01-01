package capacity

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// 节点系统盘：按 diskFullPct（kubelet 默认的驱逐线 90%）算满；其余种类仍按 100%
func TestForecastOf_DiskFullLine(t *testing.T) {
	p := model.DefaultCapacityParams()
	if p.DiskFullPct != 90 {
		t.Fatalf("系统盘的满线默认 90：%v", p.DiskFullPct)
	}
	disk := model.CapacityForecast{Key: "node_disk:node-06", Kind: model.CapacityKindNodeDisk, Mount: "/"}

	// 8 天从 15.7% 涨到 25.15%，每天约 1.31 个百分点：按 90% 约 49 天（按 100% 约 57 天）
	h := []model.CapacityPoint{}
	for i, v := range []float64{15.70, 18.10, 19.11, 19.84, 21.44, 23.43, 24.02, 25.15} {
		h = append(h, model.CapacityPoint{Day: today.AddDate(0, 0, i-7).Format(dayLayout), Value: v})
	}
	d := forecastOf(disk, h, today, p, nil)
	if d.Item.FullPct != 90 || d.Item.Eta.State != model.CapacityEtaDays || *d.Item.Eta.Days < 45 || *d.Item.Eta.Days > 53 {
		t.Fatalf("按 90%% 算：%+v %+v", d.Item.FullPct, d.Item.Eta)
	}
	for _, pt := range d.Projection {
		if pt.Value > 90 || pt.High > 90 {
			t.Fatalf("往后推封顶在满线 90：%+v", pt)
		}
	}
	if d.Item.Mount != "/" {
		t.Errorf("挂载点照带：%q", d.Item.Mount)
	}
	if d := forecastOf(disk, series(10, 90.5, 0, 0), today, p, nil); d.Item.Eta.State != model.CapacityEtaAlready || d.Item.Tone != "crit" {
		t.Errorf("过了 90%% 就算满：%+v", d.Item)
	}
	vol := model.CapacityForecast{Key: "volume:data:db", Kind: model.CapacityKindVolume}
	if d := forecastOf(vol, series(10, 90.5, 0.01, 0.1), today, p, nil); d.Item.FullPct != 100 || d.Item.Eta.State == model.CapacityEtaAlready {
		t.Errorf("存储卷仍按 100%%：%+v", d.Item)
	}
}

// 每个节点挑一块：与节点表同一份主磁盘规则（根分区；没有时取容量最大的已挂载分区）
func TestCollectDaily_PrimaryDisk(t *testing.T) {
	day := today.Format(dayLayout)
	yesterday := today.AddDate(0, 0, -1).Format(dayLayout)
	cases := []struct {
		name      string
		disks     []metrics.NodeDiskDay
		wantMount string
		wantNow   float64
	}{
		{"根分区优先，即使更小", []metrics.NodeDiskDay{
			{Node: "n", Mount: "/data", Device: "/dev/sdb1", Day: day, MaxPct: 70, TotalBytes: 4 << 40},
			{Node: "n", Mount: "/", Device: "/dev/sda2", Day: yesterday, MaxPct: 24, TotalBytes: 400 << 30},
			{Node: "n", Mount: "/", Device: "/dev/sda2", Day: day, MaxPct: 25, TotalBytes: 400 << 30},
		}, "/", 25},
		{"/boot、/boot/efi 不选", []metrics.NodeDiskDay{
			{Node: "n", Mount: "/boot", Device: "/dev/sda1", Day: day, MaxPct: 16, TotalBytes: 2 << 30},
			{Node: "n", Mount: "/boot/efi", Device: "/dev/sda0", Day: day, MaxPct: 1, TotalBytes: 1 << 30},
			{Node: "n", Mount: "/", Device: "/dev/mapper/vg-root", Day: day, MaxPct: 25, TotalBytes: 450 << 30},
		}, "/", 25},
		{"没有根分区取最大的", []metrics.NodeDiskDay{
			{Node: "n", Mount: "/boot", Device: "/dev/sda1", Day: day, MaxPct: 16, TotalBytes: 2 << 30},
			{Node: "n", Mount: "/var/lib/k0s", Device: "/dev/sdb1", Day: day, MaxPct: 40, TotalBytes: 200 << 30},
		}, "/var/lib/k0s", 40},
		{"同一块设备挂在几个挂载点：只出一项", []metrics.NodeDiskDay{
			{Node: "n", Mount: "/", Device: "/dev/nvme0n1p2", Day: day, MaxPct: 13, TotalBytes: 915 << 30},
			{Node: "n", Mount: "/srv/nfs/ssd", Device: "/dev/nvme0n1p2", Day: day, MaxPct: 13, TotalBytes: 915 << 30},
			{Node: "n", Mount: "/srv/nfs/k8s", Device: "/dev/nvme0n1p2", Day: day, MaxPct: 13, TotalBytes: 915 << 30},
			{Node: "n", Mount: "/srv/nfs/hdd", Device: "/dev/sdc1", Day: day, MaxPct: 75.9, TotalBytes: 7 << 40},
		}, "/", 13},
	}
	for _, c := range cases {
		fresh := map[string]freshEntry{}
		collectDaily(fresh, &metrics.CapacityDaily{Disks: c.disks}, nil)
		disks := 0
		for _, e := range fresh {
			if e.item.Kind == model.CapacityKindNodeDisk {
				disks++
			}
		}
		e, ok := fresh["node_disk:n"]
		if !ok || disks != 1 {
			t.Errorf("%s：每个节点一项 %+v", c.name, fresh)
			continue
		}
		last := e.points[len(e.points)-1]
		if e.item.Mount != c.wantMount || e.item.Subject.Name != "n" || last.Value != c.wantNow || last.Day != day {
			t.Errorf("%s：挑了 %q，最后一天 %+v", c.name, e.item.Mount, last)
		}
	}
}

// 第一次计算：节点系统盘与节点内存一样累到 MinDays 就预测；节点下线 7 天后删掉，截断的那一轮不删
func TestRefresh_NodeDisk(t *testing.T) {
	daily := &metrics.CapacityDaily{Nodes: []metrics.NodeMemoryDay{}, Volumes: []metrics.VolumeDay{}}
	for i := 7; i >= 0; i-- {
		daily.Disks = append(daily.Disks, metrics.NodeDiskDay{Node: "node-06", Mount: "/", Device: "/dev/mapper/vg-root", FSType: "ext4",
			Day: today.AddDate(0, 0, -i).Format(dayLayout), MaxPct: 15 + 1.3*float64(7-i), TotalBytes: 487900000000})
	}
	s, repo := newTestService(&fakeAgent{daily: daily}, nil)
	ctx := context.Background()
	_ = s.save(ctx, "c1", kindForecast, "node_disk:gone", today, model.CapacityForecastDetail{
		Item:    model.CapacityForecast{Key: "node_disk:gone", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "gone"}, Mount: "/"},
		History: []model.CapacityPoint{{Day: today.AddDate(0, 0, -12).Format(dayLayout), Value: 40}}})
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := repo.rows["c1|forecast|node_disk:gone"]; ok {
		t.Error("下线超过 7 天的节点删掉它的系统盘预测")
	}
	d, err := s.ForecastDetail(ctx, "c1", "node_disk:node-06")
	if err != nil {
		t.Fatal(err)
	}
	if d.Item.Mount != "/" || d.Item.FullPct != 90 || d.Item.Eta.State != model.CapacityEtaDays || d.Item.CapacityBytes != 487900000000 || d.Item.NowPct != 24.1 {
		t.Errorf("系统盘一项：%+v", d.Item)
	}
	list, _ := s.Forecasts(ctx, "c1")
	if list.Params.DiskFullPct != 90 {
		t.Errorf("满线随参数下发：%+v", list.Params)
	}
}

// 加满线之前存下的结果没有 fullPct：读的时候按种类补上（不等下一次计算）
func TestForecasts_OldRowsGetFullLine(t *testing.T) {
	s, _ := newTestService(&fakeAgent{fail: true}, nil)
	ctx := context.Background()
	old := `{"item":{"key":"volume:data:db","kind":"volume","subject":{"namespace":"data","name":"db"},"nowPct":40,"eta":{"state":"never"}},"history":[],"projection":[]}`
	var d model.CapacityForecastDetail
	_ = json.Unmarshal([]byte(old), &d)
	_ = s.save(ctx, "c1", kindForecast, "volume:data:db", today, d)
	list, err := s.Forecasts(ctx, "c1")
	if err != nil || len(list.Items) != 1 || list.Items[0].FullPct != 100 {
		t.Fatalf("旧结果按种类补满线：%+v %v", list, err)
	}
	if det, _ := s.ForecastDetail(ctx, "c1", "volume:data:db"); det.Item.FullPct != 100 {
		t.Errorf("详情同样补上：%+v", det.Item)
	}
}
