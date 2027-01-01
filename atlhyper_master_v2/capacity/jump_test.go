package capacity

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// days 从 today 往前排的每天最大值（最后一个是今天）
func days(values ...float64) []model.CapacityPoint {
	out := make([]model.CapacityPoint, len(values))
	for i, v := range values {
		out[i] = model.CapacityPoint{Day: today.AddDate(0, 0, i-len(values)+1).Format(dayLayout), Value: v}
	}
	return out
}

var diskItem = model.CapacityForecast{Key: "node_disk:node-a", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-a"}, Mount: "/"}

// 平了 7 天，最后一天跳上去：跳变单独说出来，不拿它外推「十几天后满」；之后还没有数据，先不估
func TestForecastOf_FlatThenJumpUp(t *testing.T) {
	p := model.DefaultCapacityParams()
	d := forecastOf(diskItem, days(12.8, 12.9, 12.9, 12.9, 12.9, 12.9, 13, 50.4), today, p, nil)
	it := d.Item
	if len(it.Jumps) != 1 || it.Jumps[0].Day != today.Format(dayLayout) || it.Jumps[0].DeltaPct != 37.4 || it.Jumps[0].Live {
		t.Fatalf("今天涨了 37.4 个百分点，要单独说：%+v", it.Jumps)
	}
	if it.Eta.State != model.CapacityEtaAfterJump || it.Eta.Days != nil || it.WeeklyGrowthPct != nil || len(d.Projection) != 0 || d.FullAt != "" {
		t.Errorf("刚跳上去：先不估多久用满，也不给每周涨多少：%+v weekly=%v", it.Eta, it.WeeklyGrowthPct)
	}
	if it.NowPct != 50.4 || it.NowSource != model.CapacityNowDailyMax {
		t.Errorf("没有实时读数时「现在」是今天的最大值：%v %s", it.NowPct, it.NowSource)
	}
	// 现在的读数还在高位（跳上去没降）：仍然先不估
	d = forecastOf(diskItem, days(12.8, 12.9, 12.9, 12.9, 12.9, 12.9, 13, 50.4), today, p, &liveReading{pct: 50.1})
	if d.Item.Eta.State != model.CapacityEtaAfterJump || d.Item.NowPct != 50.1 || d.Item.NowSource != model.CapacityNowLive {
		t.Errorf("实时读数仍在高位：先不估，现在取实时值：%+v", d.Item)
	}
}

// 跳上去又降回来：两次跳变都单独说，涨速按跳变之外的天算（平的 → 不会满）
func TestForecastOf_JumpUpThenBack(t *testing.T) {
	p := model.DefaultCapacityParams()
	// 第二天的最大值已经降回来
	d := forecastOf(diskItem, days(12.8, 12.9, 12.9, 12.9, 12.9, 12.9, 13, 50.4, 14), today, p, nil)
	if len(d.Item.Jumps) != 2 || d.Item.Jumps[0].DeltaPct != 37.4 || d.Item.Jumps[1].DeltaPct != -36.4 {
		t.Fatalf("一涨一降两次跳变：%+v", d.Item.Jumps)
	}
	if d.Item.Eta.State == model.CapacityEtaDays && *d.Item.Eta.Days < 365 {
		t.Errorf("跳变不算进涨速，平的不会在一年内满：%+v", d.Item.Eta)
	}
	if d.Item.WeeklyGrowthPct == nil || *d.Item.WeeklyGrowthPct > 0.5 {
		t.Errorf("每周涨只算跳变之外的：%v", d.Item.WeeklyGrowthPct)
	}
	// 今天的最大值还在高位，但现在的读数已经降回来（今天之内降的）
	d = forecastOf(diskItem, days(12.8, 12.9, 12.9, 12.9, 12.9, 12.9, 13, 50.4), today, p, &liveReading{pct: 14})
	if len(d.Item.Jumps) != 2 || !d.Item.Jumps[1].Live || d.Item.Jumps[1].DeltaPct != -36.4 || d.Item.Jumps[1].Day != today.Format(dayLayout) {
		t.Fatalf("现在比今天的最大值降了 36.4：%+v", d.Item.Jumps)
	}
	if d.Item.NowPct != 14 || d.Item.NowSource != model.CapacityNowLive {
		t.Errorf("「现在」与节点页同一个实时读数：%v %s", d.Item.NowPct, d.Item.NowSource)
	}
	if d.Item.Eta.State == model.CapacityEtaAfterJump || (d.Item.Eta.State == model.CapacityEtaDays && *d.Item.Eta.Days < 365) {
		t.Errorf("已经降回来：照跳变之外的涨法估（平的）：%+v", d.Item.Eta)
	}
	for _, pt := range d.Projection {
		if pt.Value > 20 {
			t.Fatalf("往后推从现在（14%%）起算：%+v", pt)
		}
	}
}

// 一直稳定地涨：没有跳变，照旧估；每天涨得多但很平均也不算跳变
func TestForecastOf_SteadyGrowthHasNoJump(t *testing.T) {
	p := model.DefaultCapacityParams()
	d := forecastOf(diskItem, series(30, 31.2, 1.27, 0.4), today, p, nil)
	if len(d.Item.Jumps) != 0 || d.Item.Eta.State != model.CapacityEtaDays || *d.Item.Eta.Days < 16 || *d.Item.Eta.Days > 19 {
		t.Errorf("稳定地涨（每天 1.27，现在约 68%%、90%% 算满）：约 18 天、没有跳变：%+v %+v", d.Item.Eta, d.Item.Jumps)
	}
	d = forecastOf(diskItem, series(10, 10, 6, 0.3), today, p, nil)
	if len(d.Item.Jumps) != 0 || d.Item.Eta.State != model.CapacityEtaDays {
		t.Errorf("每天涨 6 个百分点但每天都一样：是持续的涨，不是跳变：%+v %+v", d.Item.Eta, d.Item.Jumps)
	}
	// 平了几天后连着两天大涨：持续地涨，不当成一次性的跳变藏起来
	d = forecastOf(diskItem, days(13, 13, 13, 13, 13, 13, 43, 73), today, p, nil)
	if len(d.Item.Jumps) != 0 || d.Item.Eta.State != model.CapacityEtaDays || *d.Item.Eta.Days > 7 {
		t.Errorf("连着两天各涨 30：持续地涨、很快会满：%+v %+v", d.Item.Eta, d.Item.Jumps)
	}
	// 中间有一次跳变、其余稳定地涨：涨速只按段内算（每天约 1），不被跳变拉高
	h := series(14, 20, 1, 0.2)
	for i := 7; i < len(h); i++ {
		h[i].Value += 20
	}
	d = forecastOf(diskItem, h, today, p, nil)
	if len(d.Item.Jumps) != 1 || d.Item.WeeklyGrowthPct == nil || *d.Item.WeeklyGrowthPct < 6 || *d.Item.WeeklyGrowthPct > 8 {
		t.Errorf("每周约涨 7、跳变一次：%v %+v", d.Item.WeeklyGrowthPct, d.Item.Jumps)
	}
}

// 数据不够：不预测；有跳变也照样说出来
func TestForecastOf_NotEnoughDays(t *testing.T) {
	p := model.DefaultCapacityParams()
	d := forecastOf(diskItem, days(13, 13, 13, 50), today, p, nil)
	if d.Item.Eta.State != model.CapacityEtaInsufficient || d.Item.WeeklyGrowthPct != nil || len(d.Projection) != 0 {
		t.Errorf("4 天：数据不够：%+v", d.Item.Eta)
	}
	if len(d.Item.Jumps) != 1 {
		t.Errorf("数据不够也要说出跳变：%+v", d.Item.Jumps)
	}
	if d := forecastOf(diskItem, nil, today, p, &liveReading{pct: 12}); d.Item.Eta.State != model.CapacityEtaInsufficient || d.Item.NowPct != 12 || d.Item.Jumps == nil {
		t.Errorf("还没有每天的数据，只有实时读数：%+v", d.Item)
	}
}

// 「现在」与节点页同一个实时读数（指标快照），不停在上次重算的值；跳变与多久用满随它一起现算
func TestForecasts_NowIsLiveReading(t *testing.T) {
	p := model.DefaultCapacityParams()
	snap := capacitySnapshot()
	snap.OTel = &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{{
		NodeName: "node-a",
		Disks:    []metrics.NodeDisk{{MountPoint: "/boot", TotalBytes: 1 << 30, UsagePct: 30}, {MountPoint: "/", TotalBytes: 100 << 30, AvailBytes: 86 << 30, UsagePct: 14}},
		Memory:   metrics.NodeMemory{TotalBytes: 8 << 30, AvailableBytes: 6 << 30, UsagePct: 25},
	}}}
	repo := &memRepo{rows: map[string]*database.CapacityResult{}}
	s := NewCapacityService(repo, &fakeAgent{}, fakeSnap{snap}, fakeClusters{}, nil, nil, Config{Params: p})
	s.now = func() time.Time { return today.Add(10 * time.Hour) }
	ctx := context.Background()

	stored := forecastOf(diskItem, days(12.8, 12.9, 12.9, 12.9, 12.9, 12.9, 13, 50.4), today, p, nil)
	stored.ComputedAt = today.Add(4 * time.Hour).Format(time.RFC3339)
	memItem := model.CapacityForecast{Key: "node_memory:node-a", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "node-a"}}
	storedMem := forecastOf(memItem, series(8, 30, 0.1, 0.2), today, p, nil)
	for key, d := range map[string]model.CapacityForecastDetail{diskItem.Key: stored, memItem.Key: storedMem} {
		if err := s.save(ctx, "c1", kindForecast, key, today.Add(4*time.Hour), d); err != nil {
			t.Fatal(err)
		}
	}

	list, err := s.Forecasts(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	var disk, mem model.CapacityForecast
	for _, it := range list.Items {
		switch it.Key {
		case diskItem.Key:
			disk = it
		case memItem.Key:
			mem = it
		}
	}
	if disk.NowPct != 14 || disk.NowSource != model.CapacityNowLive || disk.UsedBytes != 14<<30 || disk.CapacityBytes != 100<<30 {
		t.Errorf("系统盘「现在」取节点读数里同一块盘：%+v", disk)
	}
	if disk.Eta.State == model.CapacityEtaAfterJump || len(disk.Jumps) != 2 || disk.Tone != "" {
		t.Errorf("跳上去又降回来了：不再算刚跳上去，也不提醒：%+v", disk)
	}
	if list.Summary.First != nil && list.Summary.First.Key == diskItem.Key && list.Summary.First.Days < 365 {
		t.Errorf("「最先用完」不再是这块盘：%+v", list.Summary.First)
	}
	if mem.NowPct != 25 || mem.NowSource != model.CapacityNowLive || mem.UsedBytes != 2<<30 {
		t.Errorf("内存「现在」取节点读数：%+v", mem)
	}
	if list.DataDays != 8 {
		t.Errorf("各项里最长有 8 天的数据：%d", list.DataDays)
	}
	if list.ComputedAt != today.Add(4*time.Hour).UTC().Format(time.RFC3339) {
		t.Errorf("上次算的时刻照旧：%s", list.ComputedAt)
	}

	detail, err := s.ForecastDetail(ctx, "c1", diskItem.Key)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Item.NowPct != 14 || len(detail.Item.Jumps) != 2 || detail.ComputedAt != stored.ComputedAt {
		t.Errorf("详情与列表同一个现算：%+v %s", detail.Item, detail.ComputedAt)
	}

	// 节点这一项没采到（采集失败）：没有实时读数，「现在」是今天的最大值、照写出处
	snap.OTel.MetricsNodes[0].Unavailable = []string{metrics.SectionDisks}
	if d, _ := s.ForecastDetail(ctx, "c1", diskItem.Key); d.Item.NowSource != model.CapacityNowDailyMax || d.Item.NowPct != 50.4 || d.Item.Eta.State != model.CapacityEtaAfterJump {
		t.Errorf("没有实时读数：%+v", d.Item)
	}
}

// 内存每天的最大值与此刻的读数本来就差几个百分点（日内的高峰与现在）：不算跳变，往后推仍从每天的最大值起算。
// 只有存储（系统盘、存储卷）的用量是累积的，今天的最大值与现在差出一大截才说明搬走或删掉了数据
func TestForecastOf_MemoryLiveBelowDailyMaxIsNotAJump(t *testing.T) {
	p := model.DefaultCapacityParams()
	mem := model.CapacityForecast{Key: "node_memory:node-a", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "node-a"}}
	d := forecastOf(mem, days(46.1, 46.3, 46.2, 46.5, 46.4, 46.6, 46.5, 46.7), today, p, &liveReading{pct: 40.2})
	if len(d.Item.Jumps) != 0 || d.Item.NowPct != 40.2 || d.Item.NowSource != model.CapacityNowLive {
		t.Errorf("内存：现在取实时读数，但不算跳变：%+v", d.Item)
	}
	if len(d.Projection) > 0 && d.Projection[0].Value < 46.5 {
		t.Errorf("往后推仍从每天的最大值起算：%+v", d.Projection[0])
	}
}
