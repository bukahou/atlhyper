package hourstats

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// written 记着写了几次、几行、内容多少字节
type written struct{ saves, rows, bytes int }

type countedHours struct {
	database.HourStatsRepository
	*written
}

func (c countedHours) Save(ctx context.Context, rows []database.HourStatsRow) error {
	c.saves++
	for _, r := range rows {
		c.rows++
		c.bytes += len(r.Payload)
	}
	return c.HourStatsRepository.Save(ctx, rows)
}

type countedDays struct {
	database.DayStatsRepository
	*written
	each map[database.DayStatsKey]int
}

func (c countedDays) Save(ctx context.Context, rows []database.DayStatsRow) error {
	c.saves++
	for _, r := range rows {
		c.rows++
		c.bytes += len(r.Payload)
		c.each[database.DayStatsKey{Part: r.Part, Day: r.Day}]++
	}
	return c.DayStatsRepository.Save(ctx, rows)
}

func countWrites(s *Service) (hours, days *written, each map[database.DayStatsKey]int) {
	hours, days, each = &written{}, &written{}, map[database.DayStatsKey]int{}
	s.repo = countedHours{s.repo, hours}
	s.days = countedDays{s.days, days, each}
	return hours, days, each
}

// 刚装上时从最近的往前补：每一天等它的各小时都备好才合，只写一次。之后每小时各类写一次、每天各份写一次
func TestWrites_OncePerHourAndDay(t *testing.T) {
	w := newWorld(testNow.Add(-4*24*time.Hour), testNow.Add(48*time.Hour), 6)
	w.addHistory(testNow.Add(-4*24*time.Hour), testNow.Add(48*time.Hour))
	now := testNow
	s := newService(t, openDB(t), w, testNow)
	s.now = func() time.Time { return now }
	hours, days, each := countWrites(s)
	fillAll(t, s)
	if len(each) != 3*4 || days.saves != len(each) {
		t.Errorf("刚装上时合了 %d 天，写了 %d 次", len(each), days.saves)
	}
	for k, n := range each {
		if n != 1 {
			t.Errorf("%s %s 写了 %d 次", k.Part, k.Day.Format(time.DateOnly), n)
		}
	}
	*hours, *days = written{}, written{}
	for range 24 {
		now = now.Add(time.Hour)
		fillAll(t, s)
	}
	if hours.saves != 24*4 || hours.rows != 24*6 { // 链路、日志、机器、网址各一次；链路一次三份
		t.Errorf("一天里按小时的写了 %d 次、%d 行", hours.saves, hours.rows)
	}
	if days.saves != 3 || days.rows != 3 {
		t.Errorf("一天里按天的写了 %d 次、%d 行", days.saves, days.rows)
	}
}

// 集群有数、却一个服务都没收到请求的那一小时：忙闲里算 0 个
func TestDays_HourWithoutServices(t *testing.T) {
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	latency, err := apm.EncodeLatencyCounts([]uint16{3}, []uint64{7})
	if err != nil {
		t.Fatal(err)
	}
	busy, err := pack(hourPayload{Traces: &apm.HourStats{Services: []apm.HourService{{Name: "web", RequestStats: apm.RequestStats{Count: 7, Latency: latency}}}}})
	if err != nil {
		t.Fatal(err)
	}
	row, err := dayRowOf(database.DayStatsKey{Part: apm.HourPartServices, Day: day}, []database.HourStatsRow{
		rowOf("c1", apm.HourPartServices, day.Unix(), 9, busy, day),
		rowOf("c1", apm.HourPartServices, day.Unix()+3600, 5, nil, day),
		rowOf("c1", apm.HourPartServices, day.Unix()+7200, 0, nil, day), // 一份数据都没有的：不知道，不算
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := unpack[history.DayStats](row.Payload)
	if err != nil || row.Hours != 2 || row.SourceRows != 14 || len(got.Services) != 1 || got.Services[0].FewestRequests != 0 || got.Services[0].MostRequests != 7 {
		t.Errorf("%v 合了 %d 小时：%+v", err, row.Hours, got.Services)
	}
}
