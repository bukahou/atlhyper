package hourstats

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
)

// fakeReading 一台机器的一份读数；fakeVisit 网址收到的一批请求
type fakeReading struct {
	at   time.Time
	node string
	cpu  float64
}

type fakeVisit struct {
	at               time.Time
	backend          string
	requests, errors int64
}

// addHistory 每 10 分钟一份读数：两台机器、一个网址
func (w *world) addHistory(from, to time.Time) {
	for at := from; at.Before(to); at = at.Add(10 * time.Minute) {
		busy := float64(at.Hour() + at.Minute()/10)
		w.readings = append(w.readings, fakeReading{at, "node-1", busy}, fakeReading{at, "node-2", 2 * busy})
		w.visits = append(w.visits, fakeVisit{at, "shop/web", 10 + int64(at.Hour()), 1})
	}
}

// expire ClickHouse 里早于 before 的都过期了
func (w *world) expire(before time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.spans = slices.DeleteFunc(w.spans, func(f fakeSpan) bool { return f.at.Before(before) })
	w.logs = slices.DeleteFunc(w.logs, func(f fakeLog) bool { return f.at.Before(before) })
	w.readings = slices.DeleteFunc(w.readings, func(f fakeReading) bool { return f.at.Before(before) })
	w.visits = slices.DeleteFunc(w.visits, func(f fakeVisit) bool { return f.at.Before(before) })
}

// historyHours 机器与网址按小时的统计（query_metrics 的 hour_stats）
func (w *world) historyHours(p command.HourStatsParams) *history.HourStats {
	out := &history.HourStats{Scheme: history.Scheme}
	machineCounts, siteCounts := map[int64]int64{}, map[int64]int64{}
	machines, sites := map[string]*history.MachineHour{}, map[string]*history.SiteHour{}
	for _, r := range w.readings {
		if !inRanges(r.at, p.Ranges) {
			continue
		}
		hour := hourOf(r.at)
		machineCounts[hour]++
		key := time.Unix(hour, 0).UTC().Format(time.RFC3339) + r.node
		if machines[key] == nil {
			machines[key] = &history.MachineHour{Hour: hour, Node: r.node}
		}
		machines[key].CPU.Add(history.Band{Lo: r.cpu, Avg: r.cpu, Hi: r.cpu, N: 1})
	}
	for _, v := range w.visits {
		if !inRanges(v.at, p.Ranges) {
			continue
		}
		hour := hourOf(v.at)
		siteCounts[hour]++
		key := time.Unix(hour, 0).UTC().Format(time.RFC3339) + v.backend
		if sites[key] == nil {
			sites[key] = &history.SiteHour{Hour: hour, Backend: v.backend, Hosts: []string{"www.example.com"}}
		}
		sites[key].AddSite(history.SiteHour{Requests: v.requests, Errors: v.errors, Latency: &history.SiteLatency{Bounds: []float64{100}, Counts: []uint64{uint64(v.requests), 0}}})
	}
	for _, part := range p.Parts {
		switch part {
		case history.PartMachines:
			for _, m := range machines {
				out.Machines = append(out.Machines, *m)
			}
		case history.PartSites:
			for _, s := range sites {
				out.Sites = append(out.Sites, *s)
			}
		case history.PartMachineCounts:
			for hour, n := range machineCounts {
				out.MachineCounts = append(out.MachineCounts, history.HourCount{Hour: hour, Count: n})
			}
		case history.PartSiteCounts:
			for hour, n := range siteCounts {
				out.SiteCounts = append(out.SiteCounts, history.HourCount{Hour: hour, Count: n})
			}
		}
	}
	slices.SortFunc(out.Machines, func(a, b history.MachineHour) int { return strings.Compare(a.Node, b.Node) })
	return out
}

// hourRows 库里存着的一份，按整点取
func hourRows(t testing.TB, db *database.DB, part string) map[int64]database.HourStatsRow {
	t.Helper()
	rows, err := db.HourStats.Load(context.Background(), "c1", part, testNow.Add(-400*24*time.Hour), testNow.Add(400*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]database.HourStatsRow{}
	for _, r := range rows {
		out[r.Hour.Unix()] = r
	}
	return out
}

// historyOf 解开一行存着的机器与网址
func historyOf(t testing.TB, payload []byte) *history.HourStats {
	t.Helper()
	p, err := unpack[hourPayload](payload)
	if err != nil {
		t.Fatal(err)
	}
	if p.History == nil {
		t.Fatal("这一行里没有机器与网址")
	}
	return p.History
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.06 }
