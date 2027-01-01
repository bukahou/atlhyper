// long_sites.go SLO 的 30 天、90 天：把存着的网址各小时、各天读出来合一遍（算法在 slo.EntryHistory），一小时只合一次。

package hourstats

import (
	"context"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/history"
)

// entryMerges 各集群合好的那一份；一个集群同时只合一遍
type entryMerges struct {
	mu   sync.Mutex
	each map[string]*entryMerge
}

type entryMerge struct {
	mu   sync.Mutex
	of   entrySource
	done *slo.EntryHistory
}

// entrySource 照哪些合的：到哪个整点、几个小时几天、一共多少行。变了就重合
type entrySource struct {
	to                 time.Time
	hours, days        int
	hourRows, dayTotal int64
}

func (m *entryMerges) of(clusterID string) *entryMerge {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.each == nil {
		m.each = map[string]*entryMerge{}
	}
	if m.each[clusterID] == nil {
		m.each[clusterID] = &entryMerge{}
	}
	return m.each[clusterID]
}

// EntryHistory 见 query.LongHistoryReader。到最近一个整点为止；最近一两个小时还没存下，晚一点才算进来
func (s *Service) EntryHistory(ctx context.Context, clusterID string) (*slo.EntryHistory, error) {
	m := s.entries.of(clusterID)
	m.mu.Lock()
	defer m.mu.Unlock()
	to := s.now().UTC().Truncate(time.Hour)
	hoursFrom, daysFrom := slo.EntryHistoryRange(to)
	source := s.entrySourceOf(clusterID, to, hoursFrom, daysFrom)
	if m.done != nil && m.of == source {
		return m.done, nil
	}
	hours, err := s.hourCells(ctx, clusterID, history.PartSites, grid{from: hoursFrom, to: to, step: time.Hour})
	if err != nil {
		return nil, fmt.Errorf("读网址的各小时: %w", err)
	}
	days, err := s.cells(ctx, clusterID, history.PartSites, grid{from: daysFrom, to: hoursFrom, step: dayStep})
	if err != nil {
		return nil, fmt.Errorf("读网址的各天: %w", err)
	}
	m.done, m.of = slo.NewEntryHistory(to, entryCells(hours), entryCells(days)), source
	return m.done, nil
}

func entryCells(cells []periodCell) []slo.EntryCell {
	out := make([]slo.EntryCell, 0, len(cells))
	for _, c := range cells {
		out = append(out, slo.EntryCell{At: c.at, Hours: c.hours, Sites: c.stats.Sites})
	}
	return out
}

func (s *Service) entrySourceOf(clusterID string, to, hoursFrom, daysFrom time.Time) entrySource {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := entrySource{to: to}
	for h, st := range s.index[clusterID][history.PartSites] {
		if h >= hoursFrom.Unix() {
			out.hours, out.hourRows = out.hours+1, out.hourRows+st.sourceRows
		}
	}
	for d, st := range s.dayIndex {
		if d.clusterID == clusterID && d.part == history.PartSites && d.day >= daysFrom.Unix() && d.day < hoursFrom.Unix() {
			out.days, out.dayTotal = out.days+1, out.dayTotal+st.sourceRows
		}
	}
	return out
}
