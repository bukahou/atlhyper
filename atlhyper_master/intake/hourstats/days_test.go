package hourstats

import (
	"bytes"
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// dayRows 库里存着的一份，按日期取
func dayRows(t testing.TB, db *database.DB, part string) map[string]database.DayStatsRow {
	t.Helper()
	rows, err := db.DayStats.Load(context.Background(), "c1", part, testNow.Add(-400*24*time.Hour), testNow.Add(400*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]database.DayStatsRow{}
	for _, r := range rows {
		out[r.Day.Format(time.DateOnly)] = r
	}
	return out
}

func dayOf(t testing.TB, r database.DayStatsRow) history.DayStats {
	t.Helper()
	d, err := unpack[history.DayStats](r.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// 过完的每一天各合一行，与把那天的读数、请求逐个算的一样；今天的不存
func TestDays_SameAsCountingTheDay(t *testing.T) {
	w := newWorld(testNow.Add(-4*24*time.Hour), testNow, 40)
	w.addHistory(testNow.Add(-4*24*time.Hour), testNow)
	db := openDB(t)
	fillAll(t, newService(t, db, w, testNow))
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	inDay := func(at time.Time) bool { return !at.Before(from) && at.Before(from.Add(24*time.Hour)) }

	for part, hours := range map[string]int{history.PartMachines: 14, history.PartSites: 14, apm.HourPartServices: 15} {
		days := dayRows(t, db, part)
		if len(days) != 4 || days["2026-12-20"].Hours != 0 { // 16 到 19 日；20 日还没过完
			t.Fatalf("%s 存了 %d 天", part, len(days))
		}
		// 第一天是 9:25 开始的：服务从 9 点那一小时算起，机器与网址从 10 点
		if first := days["2026-12-16"]; first.Hours != hours || days["2026-12-18"].Hours != 24 {
			t.Errorf("%s：第一天合了 %d 小时、中间那天 %d 小时", part, first.Hours, days["2026-12-18"].Hours)
		}
	}

	machine := dayOf(t, dayRows(t, db, history.PartMachines)["2026-12-18"]).Machines[1]
	want := history.Band{}
	for _, r := range w.readings {
		if r.node == "node-2" && inDay(r.at) {
			want.Add(history.Band{Lo: r.cpu, Avg: r.cpu, Hi: r.cpu, N: 1})
		}
	}
	if got := machine.CPU; machine.Node != "node-2" || machine.Hour != from.Unix() || got.Lo != want.Lo || got.Hi != want.Hi || got.N != want.N || !near(got.Avg, want.Avg) {
		t.Errorf("机器一天 %+v，应为 %+v", machine, want)
	}
	site := dayOf(t, dayRows(t, db, history.PartSites)["2026-12-18"]).Sites[0]
	var requests, errors int64
	for _, v := range w.visits {
		if inDay(v.at) {
			requests, errors = requests+v.requests, errors+v.errors
		}
	}
	if site.Requests != requests || site.Errors != errors || site.Latency.Counts[0] != uint64(requests) || len(site.Hosts) != 1 {
		t.Errorf("网址一天 %+v，应为 %d 个请求、%d 个失败", site, requests, errors)
	}

	for _, d := range dayOf(t, dayRows(t, db, apm.HourPartServices)["2026-12-18"]).Services {
		var spans []fakeSpan
		perHour := map[int64][]fakeSpan{}
		var failed int64
		for _, f := range w.spans {
			if !f.client && inDay(f.at) && f.ref() == (apm.ServiceRef{Namespace: d.Namespace, Name: d.Name, Environment: d.Environment}) {
				spans = append(spans, f)
				perHour[hourOf(f.at)] = append(perHour[hourOf(f.at)], f)
				if f.failed {
					failed++
				}
			}
		}
		most, fewest := 0, len(spans)
		for h := from.Unix(); h < from.Unix()+daySeconds; h += 3600 {
			most, fewest = max(most, len(perHour[h])), min(fewest, len(perHour[h]))
		}
		if d.Count != int64(len(spans)) || d.Errors != failed || d.MostRequests != int64(most) || d.FewestRequests != int64(fewest) {
			t.Errorf("%s 一天 %d 个请求、%d 个失败、每小时 %d 到 %d；应为 %d、%d、%d 到 %d", fmtRef(refOf(&d.HourService)), d.Count, d.Errors, d.FewestRequests, d.MostRequests, len(spans), failed, fewest, most)
		}
		var latency apm.LatencyCounts
		if err := latency.Add(d.Latency, d.MinNs, d.MaxNs); err != nil {
			t.Fatal(err)
		}
		checkQuantile(t, "一天的 P95", latency.QuantileMs(0.95), spans, 0.95)
		checkQuantile(t, "最慢一小时的 P95", d.SlowestP95Ms, perHour[d.SlowestHour], 0.95)
	}
}

// 主控停过：那天只有几个小时也照样合，记着几个小时；后来补上了重合一次；没有变化的不再写
func TestDays_MergedAgainWhenHoursArrive(t *testing.T) {
	w := newWorld(testNow.Add(-3*24*time.Hour), testNow, 6)
	w.addHistory(testNow.Add(-3*24*time.Hour), testNow)
	db := openDB(t)
	// 18 日 20 点之后的先没有收到（那台机器攒着没送出来）
	cut := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	all := w.readings
	w.readings, w.visits, w.spans = nil, nil, nil
	for _, r := range all {
		if r.at.Before(cut) || !r.at.Before(cut.Add(4*time.Hour)) {
			w.readings = append(w.readings, r)
		}
	}
	now := testNow
	s := newService(t, db, w, testNow)
	s.now = func() time.Time { return now }
	fillAll(t, s)
	before := dayRows(t, db, history.PartMachines)
	if got := before["2026-12-18"]; got.Hours != 20 || before["2026-12-19"].Hours != 24 {
		t.Fatalf("18 日合了 %d 小时，19 日 %d 小时", got.Hours, before["2026-12-19"].Hours)
	}
	w.readings = all
	now = now.Add(checkEvery)
	fillAll(t, s)
	after := dayRows(t, db, history.PartMachines)
	if got := after["2026-12-18"]; got.Hours != 24 || got.SourceRows != 24*12 || !got.ComputedAt.Equal(now.Truncate(time.Second)) {
		t.Errorf("补上之后 18 日合了 %d 小时、%d 份读数", got.Hours, got.SourceRows)
	}
	if !after["2026-12-19"].ComputedAt.Equal(before["2026-12-19"].ComputedAt) {
		t.Error("没有变化的 19 日又写了一遍")
	}
}

// 小时到期清掉、ClickHouse 清空、主控重启都不改已经合好的天；天自己到 1 年才清
func TestDays_OutliveTheHours(t *testing.T) {
	w, db, _, _ := storedDays(t)
	before := map[string]map[string]database.DayStatsRow{}
	for _, part := range longParts {
		if before[part] = dayRows(t, db, part); len(before[part]) != 3 {
			t.Fatalf("%s 存了 %d 天", part, len(before[part]))
		}
	}
	unchanged := func(when string, now time.Time) {
		t.Helper()
		s := newService(t, db, w, now)
		fillAll(t, s)
		purgeAll(t, s, now)
		fillAll(t, s)
		for _, part := range longParts {
			after := dayRows(t, db, part)
			for day, row := range before[part] {
				if !bytes.Equal(after[day].Payload, row.Payload) || after[day].SourceRows != row.SourceRows || !after[day].ComputedAt.Equal(row.ComputedAt) {
					t.Fatalf("%s：%s %s 变了", when, part, day)
				}
			}
		}
	}
	w.expire(testNow)
	unchanged("ClickHouse 清空之后", testNow.Add(checkEvery))
	// 92 天之后：17 日的小时还剩后半天，之前的都清掉了
	unchanged("小时清掉一半时", time.Date(2027, 3, 18, 12, 30, 0, 0, time.UTC))
	unchanged("小时全清掉之后", testNow.Add(300*24*time.Hour))
	s := newService(t, db, w, testNow.Add(400*24*time.Hour))
	purgeAll(t, s, testNow.Add(400*24*time.Hour))
	if n := len(dayRows(t, db, history.PartMachines)); n != 0 || len(s.dayIndex) != 0 {
		t.Errorf("过了 1 年还有 %d 天，目录里 %d", n, len(s.dayIndex))
	}
}

// 存着的一小时坏了：那一天先不合、记下来，别的照常；取法换了版本的重合一次
func TestDays_BrokenHourAndOlderScheme(t *testing.T) {
	w := newWorld(testNow.Add(-3*24*time.Hour), testNow, 6)
	w.addHistory(testNow.Add(-3*24*time.Hour), testNow)
	db := openDB(t)
	hour := time.Date(2026, 12, 18, 5, 0, 0, 0, time.UTC)
	n := int64(12)
	broken := rowOf("c1", history.PartMachines, hour.Unix(), n, []byte("坏的"), testNow)
	if err := db.HourStats.Save(context.Background(), []database.HourStatsRow{broken}); err != nil {
		t.Fatal(err)
	}
	fillAll(t, newService(t, db, w, testNow))
	days := dayRows(t, db, history.PartMachines)
	if _, merged := days["2026-12-18"]; merged || len(days) != 2 || len(dayRows(t, db, history.PartSites)) != 3 {
		t.Errorf("坏了一小时：机器存了 %d 天，网址 %d 天", len(days), len(dayRows(t, db, history.PartSites)))
	}
	old := days["2026-12-19"]
	old.Scheme, old.Payload = 1, []byte("旧的写法")
	if err := db.DayStats.Save(context.Background(), []database.DayStatsRow{old}); err != nil {
		t.Fatal(err)
	}
	fillAll(t, newService(t, db, w, testNow))
	if got := dayRows(t, db, history.PartMachines)["2026-12-19"]; got.Scheme != daySchemeOf(history.PartMachines) || len(dayOf(t, got).Machines) != 2 {
		t.Errorf("旧版本合的那天没有重合：第 %d 版", got.Scheme)
	}
}
