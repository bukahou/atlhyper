package hourstats

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/history"
)

// countedLoads 读了几次按小时的
type countedLoads struct {
	database.HourStatsRepository
	n *int
}

func (c countedLoads) Load(ctx context.Context, clusterID, part string, from, to time.Time) ([]database.HourStatsRow, error) {
	*c.n++
	return c.HourStatsRepository.Load(ctx, clusterID, part, from, to)
}

func entryHistory(t testing.TB, s *Service) *slo.EntryHistory {
	t.Helper()
	h, err := s.EntryHistory(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// 30 天档就是存着的各小时逐个加起来的；最近还没存下的一两个小时不算
func TestEntryHistory_FromStoredHours(t *testing.T) {
	now := date(9, 20).Add(10*time.Hour + 20*time.Minute)
	w := newWorld(now, now, 0)
	w.addHistory(now.Add(-5*24*time.Hour), now)
	s := newService(t, openDB(t), w, now)
	fillAll(t, s)

	var requests, errors int64
	held := map[int64]bool{}
	for h := range s.index["c1"][history.PartSites] {
		held[h] = true
	}
	for _, v := range w.visits {
		if held[hourOf(v.at)] {
			requests, errors = requests+v.requests, errors+v.errors
		}
	}
	got := entryHistory(t, s).Window("30d", slo.Entry{Host: "www.example.com", Backends: []string{"shop/web"}})
	if len(got.Current) != 1 || got.Current[0].TotalRequests != requests || got.Current[0].TotalErrors != errors || requests == 0 {
		t.Errorf("%+v，逐个加是 %d / %d", got.Current, requests, errors)
	}
	if got.Coverage.Held != time.Duration(len(held))*time.Hour || len(got.Previous) != 0 {
		t.Errorf("有数的 %v，应为 %d 小时；上一段 %+v", got.Coverage.Held, len(held), got.Previous)
	}
}

// 按天的续在按小时的前面：90 天档的上一段
func TestEntryHistory_OlderDays(t *testing.T) {
	now := date(9, 20).Add(10 * time.Hour)
	s := newService(t, openDB(t), newWorld(now, now, 0), now)
	hoursFrom, daysFrom := slo.EntryHistoryRange(now)
	for at := daysFrom.Add(-3 * dayStep); at.Before(hoursFrom); at = at.Add(dayStep) {
		saveDay(t, s, history.PartSites, at, 24, history.DayStats{Sites: []history.SiteHour{{Hour: at.Unix(), Backend: "shop/web", Hosts: []string{"www.example.com"}, Requests: 100, Errors: 5}}})
	}
	got := entryHistory(t, s).Window("90d", slo.Entry{Host: "www.example.com", Backends: []string{"shop/web"}})
	if len(got.Current) != 0 || len(got.Previous) != 1 || got.Previous[0].TotalRequests != 9000 || got.Previous[0].TotalErrors != 450 {
		t.Errorf("现在 %+v，上一段 %+v", got.Current, got.Previous)
	}
}

// 一小时只合一遍；又存下一个小时、更正了一个小时的要重合
func TestEntryHistory_Reused(t *testing.T) {
	now := date(9, 20).Add(10 * time.Hour)
	w := newWorld(now, now, 0)
	w.addHistory(now.Add(-2*24*time.Hour), now)
	s := newService(t, openDB(t), w, now)
	fillAll(t, s)
	reads := 0
	s.repo = countedLoads{s.repo, &reads}
	first := entryHistory(t, s)
	if again := entryHistory(t, s); again != first || reads != 1 {
		t.Errorf("没变时应留着用：读了 %d 次", reads)
	}
	s.mu.Lock()
	for h, st := range s.index["c1"][history.PartSites] {
		st.sourceRows++
		s.index["c1"][history.PartSites][h] = st
		break
	}
	s.mu.Unlock()
	if again := entryHistory(t, s); again == first || reads != 2 {
		t.Errorf("更正过一个小时应重合：读了 %d 次", reads)
	}
	s.now = func() time.Time { return now.Add(time.Hour) }
	if entryHistory(t, s); reads != 3 {
		t.Errorf("过了一个小时应重合：读了 %d 次", reads)
	}
}

// BenchmarkEntryHistory 15 个后端 90 天按小时、90 天按天合一遍
func BenchmarkEntryHistory(b *testing.B) {
	to := date(9, 20)
	hoursFrom, daysFrom := slo.EntryHistoryRange(to)
	sites := func(at int64) (out []history.SiteHour) {
		for i := range 15 {
			out = append(out, history.SiteHour{Hour: at, Backend: "shop/service-" + string(rune('a'+i)), Hosts: []string{string(rune('a'+i)) + ".example.com"}, Requests: 500, Errors: 1,
				Latency: &history.SiteLatency{Bounds: []float64{5, 10, 25, 50, 75, 100, 250, 500, 1000}, Counts: []uint64{10, 20, 50, 100, 200, 80, 30, 8, 1, 1}}})
		}
		return out
	}
	hours := []slo.EntryCell{}
	for at := hoursFrom; at.Before(to); at = at.Add(time.Hour) {
		payload, _ := pack(hourPayload{History: &history.HourStats{Sites: sites(at.Unix())}})
		p, _ := unpack[hourPayload](payload)
		hours = append(hours, slo.EntryCell{At: at.Unix(), Hours: 1, Sites: p.History.Sites})
	}
	days := []slo.EntryCell{}
	for at := daysFrom; at.Before(hoursFrom); at = at.Add(dayStep) {
		days = append(days, slo.EntryCell{At: at.Unix(), Hours: 24, Sites: sites(at.Unix())})
	}
	b.ReportAllocs()
	for b.Loop() {
		slo.NewEntryHistory(to, hours, days)
	}
}
