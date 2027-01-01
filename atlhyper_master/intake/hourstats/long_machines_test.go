package hourstats

import (
	"context"
	"math"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/history"
)

const day = 24 * time.Hour

// addMinutes 一台机器每分钟一份读数：一天里忙闲不一，每天也不一样
func (w *world) addMinutes(node string, from, to time.Time) {
	for at := from.Truncate(time.Minute); at.Before(to); at = at.Add(time.Minute) {
		busy := 20 + 15*math.Sin(float64(at.Unix()%86400)/86400*2*math.Pi) + float64(at.Day())/2
		w.readings = append(w.readings, fakeReading{at, node, math.Round(busy*10) / 10})
	}
}

// saveDay 直接存一天：早就过了 ClickHouse 与按小时的保留期的
func saveDay(t testing.TB, s *Service, part string, at time.Time, hours int, stats history.DayStats) {
	t.Helper()
	payload, err := pack(stats)
	if err != nil {
		t.Fatal(err)
	}
	row := database.DayStatsRow{Payload: payload, ComputedAt: at, DayStatsKey: database.DayStatsKey{
		ClusterID: "c1", Part: part, Day: at, Scheme: daySchemeOf(part), Hours: hours, SourceRows: int64(hours) * 60}}
	if err := s.days.Save(context.Background(), []database.DayStatsRow{row}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberDay(row.DayStatsKey)
}

func machineHistory(t testing.TB, s *Service, node string, from, to time.Time) *model.NodeMetricsHistoryResponse {
	t.Helper()
	got, err := s.MachineHistory(context.Background(), "c1", node, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func date(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

// 按天的：每一格与把那天的读数逐个算的一样（今天的用已经过去的几小时）；一份读数都没有的那天不出点，只有几小时的写明几小时
func TestMachineHistory_ByDay(t *testing.T) {
	w := &world{}
	w.addMinutes("node-1", testNow.Add(-20*day), date(12, 10))
	w.addMinutes("node-1", date(12, 11).Add(21*time.Hour), testNow)
	w.addMinutes("node-2", testNow.Add(-20*day), testNow)
	db := openDB(t)
	s := newService(t, db, w, testNow)
	fillAll(t, s)
	w.take()
	got := machineHistory(t, s, "node-1", testNow.Add(-20*day), testNow)
	if len(w.take()) > 0 {
		t.Error("⛔ 存着的不向 Station 问")
	}
	if got.Source != model.HistoryStored || got.StepSeconds != 86400 || !got.Start.Equal(date(11, 30)) || !got.End.Equal(testNow) {
		t.Fatalf("%s，一格 %d 秒，%s 到 %s", got.Source, got.StepSeconds, got.Start, got.End)
	}
	if got.DataFrom == nil || !got.DataFrom.Equal(date(11, 30).Add(10*time.Hour)) {
		t.Errorf("从哪一刻开始有数：%v", got.DataFrom)
	}
	cpu := got.Data["cpu"]
	if len(cpu) != 20 { // 11-30 到 12-20 共 21 天，10 日没有读数
		t.Fatalf("%d 个点", len(cpu))
	}
	lastHour := testNow.Truncate(time.Hour).Add(-time.Hour) // 最近一个备好的小时
	hours := map[string]int{"2026-11-30": 14, "2026-12-11": 3, "2026-12-20": 9}
	if _, stored := s.lookup("c1", history.PartMachines, lastHour.Unix()); !stored {
		hours["2026-12-20"], lastHour = 8, lastHour.Add(-time.Hour)
	}
	for _, p := range cpu {
		at, err := time.Parse(time.RFC3339, p.Timestamp)
		if err != nil || !at.Equal(at.Truncate(day)) || at.Equal(date(12, 10)) {
			t.Fatalf("格子的时刻 %s", p.Timestamp)
		}
		var sum, lo, hi float64
		n := 0
		for _, r := range w.readings {
			if r.node != "node-1" || r.at.Before(at) || !r.at.Before(at.Add(day)) || r.at.Before(*got.DataFrom) || !r.at.Before(lastHour.Add(time.Hour)) {
				continue
			}
			if n++; n == 1 {
				lo, hi = r.cpu, r.cpu
			}
			sum, lo, hi = sum+r.cpu, min(lo, r.cpu), max(hi, r.cpu)
		}
		if n == 0 || p.Min == nil || p.Max == nil || !near(p.Value, sum/float64(n)) || !near(*p.Min, lo) || !near(*p.Max, hi) {
			t.Errorf("%s：%+v，应为平均 %.2f、%.1f 到 %.1f", p.Timestamp, p, sum/float64(n), lo, hi)
		}
		if p.Hours != hours[at.Format(time.DateOnly)] {
			t.Errorf("%s 只有 %d 小时，应为 %d", p.Timestamp, p.Hours, hours[at.Format(time.DateOnly)])
		}
	}
	if none := machineHistory(t, s, "nobody", testNow.Add(-20*day), testNow); none.Data["cpu"] == nil || len(none.Data["cpu"]) != 0 || none.DataFrom == nil {
		t.Errorf("没有这台的给空的：%+v", none)
	}
}

// 14 天以内、还在 90 天里的按小时；更长的、更早的按天，合之前的小时到期清掉了也看得到
func TestMachineHistory_StepAndReach(t *testing.T) {
	w := &world{}
	w.addMinutes("node-1", testNow.Add(-16*day), testNow)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	early := testNow.Truncate(day).Add(-300 * day)
	saveDay(t, s, history.PartMachines, early, 24, history.DayStats{Machines: []history.MachineHour{{Hour: early.Unix(), Node: "node-1", CPU: history.Band{Lo: 1, Avg: 2, Hi: 3, N: 1440}}}})

	for name, c := range map[string]struct {
		from, to time.Time
		step     int64
		points   int
	}{
		"14 天":           {testNow.Add(-15 * day), testNow.Add(-1 * day), 3600, 14*24 + 1},
		"多一点就按天":         {testNow.Add(-15 * day), testNow.Add(-23 * time.Hour), 86400, 15},
		"一年":             {testNow.Add(-365 * day), testNow, 86400, 1 + 17},
		"90 天以前的几天只有按天的": {early.Add(-day), early.Add(2 * day), 86400, 1},
		"装上之前":           {testNow.Add(-40 * day), testNow.Add(-30 * day), 3600, 0},
		"到以后":            {testNow.Add(-13 * day), testNow.Add(3 * day), 3600, -1},
	} {
		got := machineHistory(t, s, "node-1", c.from, c.to)
		if got.StepSeconds != c.step || got.End.After(testNow) || c.points >= 0 && len(got.Data["cpu"]) != c.points {
			t.Errorf("%s：一格 %d 秒、%d 个点、到 %s，应为 %d 秒 %d 个", name, got.StepSeconds, len(got.Data["cpu"]), got.End, c.step, c.points)
		}
		if got.DataFrom == nil || !got.DataFrom.Equal(early) {
			t.Errorf("%s 从 %v 开始有数", name, got.DataFrom)
		}
		for _, p := range got.Data["cpu"] {
			if c.step == 3600 && p.Hours != 0 {
				t.Fatalf("按小时的不写几小时：%+v", p)
			}
		}
	}

	empty := machineHistory(t, newService(t, openDB(t), &world{}, testNow), "node-1", testNow.Add(-20*day), testNow)
	if empty.DataFrom != nil || len(empty.Data["cpu"]) != 0 || empty.StepSeconds != 86400 {
		t.Errorf("还什么都没存：%+v", empty)
	}
}

// 每一样的键与现查的一样：根分区、主磁盘在 Data 里，各个分区、各块盘另给；没有读数的那几样是空的
func TestMachineHistory_Keys(t *testing.T) {
	band := func(avg float64) history.Band { return history.Band{Lo: avg - 1, Avg: avg, Hi: avg + 2, N: 60} }
	s := newService(t, openDB(t), &world{}, testNow)
	first, second := testNow.Truncate(day).Add(-100*day), testNow.Truncate(day).Add(-99*day)
	saveDay(t, s, history.PartMachines, first, 24, history.DayStats{Machines: []history.MachineHour{{Hour: first.Unix(), Node: "machine/nas",
		CPU: band(10), Memory: band(20), Load: band(3), Temp: band(50), NetRx: band(100), NetTx: band(40),
		Mounts: []history.MountHour{{Mount: "/", Device: "/dev/sda1", Bytes: 100, Used: band(30)}, {Mount: "/data", Device: "/dev/sdb1", Bytes: 900, Used: band(70)}},
		Disks:  []history.DiskHour{{Device: "sda", Read: band(7), Write: band(8), Primary: true}, {Device: "sdb", Read: band(1000), Write: band(2000)}}}}})
	saveDay(t, s, history.PartMachines, second, 24, history.DayStats{Machines: []history.MachineHour{{Hour: second.Unix(), Node: "machine/nas",
		CPU: band(12), Mounts: []history.MountHour{{Mount: "/", Device: "/dev/sda1", Bytes: 200, Used: band(31)}},
		Disks: []history.DiskHour{{Device: "sda", Read: band(9), Write: band(10)}, {Device: "sdb", Read: band(1), Write: band(2), Primary: true}}}}})

	got := machineHistory(t, s, "machine/nas", first, second.Add(day))
	for key, want := range map[string][]float64{"cpu": {10, 12}, "memory": {20}, "load": {3}, "temp": {50}, "tempMax": {52}, "netRx": {100}, "netTx": {40}, "network": {140},
		"disk": {30, 31}, "diskRead": {7, 1}, "diskWrite": {8, 2}, "diskIO": {15, 3}} {
		points := got.Data[key]
		if len(points) != len(want) {
			t.Errorf("%s 有 %d 个点，应为 %d", key, len(points), len(want))
			continue
		}
		summed := key == "network" || key == "diskIO" || key == "tempMax"
		for i, p := range points {
			if p.Value != want[i] || (p.Min == nil) != summed || (p.Max == nil) != summed || !summed && (*p.Min != want[i]-1 || *p.Max != want[i]+2) {
				t.Errorf("%s 第 %d 点 %+v，应为 %v", key, i, p, want[i])
			}
			if p.Hours != 1 { // 一天 1440 份，这里只有 60 份
				t.Errorf("%s 只有一小时的读数：%d", key, p.Hours)
			}
		}
	}
	for _, key := range []string{"cpuUser", "memPressure"} {
		if _, given := got.Data[key]; given {
			t.Errorf("%s 没有存，不该给一条空的", key)
		}
	}
	if len(got.Mounts) != 2 || got.Mounts[0].Mount != "/" || got.Mounts[0].TotalBytes != 200 || len(got.Mounts[0].Used) != 2 || got.Mounts[1].TotalBytes != 900 || len(got.Mounts[1].Used) != 1 {
		t.Errorf("各个分区 %+v", got.Mounts)
	}
	if len(got.Disks) != 2 || got.Disks[0].Device != "sda" || got.Disks[0].Primary || !got.Disks[1].Primary || len(got.Disks[1].Read) != 2 || got.Disks[1].Write[0].Value != 2000 {
		t.Errorf("各块盘 %+v", got.Disks)
	}
}

// 有一格读不出来：报错，⛔ 不当成那天没有数
func TestMachineHistory_BrokenRow(t *testing.T) {
	s := newService(t, openDB(t), &world{}, testNow)
	at := testNow.Truncate(day).Add(-30 * day)
	row := database.DayStatsRow{Payload: []byte("不是压缩的"), ComputedAt: at, DayStatsKey: database.DayStatsKey{ClusterID: "c1", Part: history.PartMachines, Day: at, Scheme: 1, Hours: 24, SourceRows: 1}}
	if err := s.days.Save(context.Background(), []database.DayStatsRow{row}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MachineHistory(context.Background(), "c1", "node-1", at, at.Add(20*day)); err == nil {
		t.Error("没有报错")
	}
}

// 早先存下的里有给 Pod 用的存储卷（挂载点、映射出来的设备）与叠在盘上的一层：不画出来
func TestMachineHistory_OwnDisksOnly(t *testing.T) {
	const pod = "/var/lib/kubelet/pods/0000-1/volumes/kubernetes.io~csi/pvc-1/mount"
	s := newService(t, openDB(t), &world{}, testNow)
	one := history.Band{Lo: 1, Avg: 2, Hi: 3, N: 60}
	saveDay(t, s, history.PartMachines, date(12, 1), 24, history.DayStats{Machines: []history.MachineHour{{Hour: date(12, 1).Unix(), Node: "node-1", CPU: one,
		Mounts: []history.MountHour{{Mount: "/", Device: "/dev/sda1", Bytes: 100, Used: one}, {Mount: pod, Device: "/dev/rbd0", Bytes: 5, Used: one}},
		Disks:  []history.DiskHour{{Device: "dm-0", Write: one}, {Device: "rbd0", Write: one}, {Device: "sda", Write: one}}}}})
	got := machineHistory(t, s, "node-1", date(11, 1), testNow)
	if len(got.Mounts) != 1 || got.Mounts[0].Mount != "/" || len(got.Disks) != 1 || got.Disks[0].Device != "sda" {
		t.Errorf("分区 %+v，盘 %+v", got.Mounts, got.Disks)
	}
}
