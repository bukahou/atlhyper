// long_cells.go 更长的历史：一段时间分成哪几格，各格存着什么，从哪一刻开始有数。只读本机的库，不向 Station 要。

package hourstats

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/history"
)

const dayStep = 24 * time.Hour

// grid 一段时间按多长一格分：整格，头尾落在格子中间的往外取齐
type grid struct {
	from, to time.Time
	step     time.Duration
}

// gridOf 短的、按小时的还没到期的按小时，其余按天（UTC）；到现在为止
func gridOf(from, to, now time.Time) grid {
	if to.After(now) {
		to = now
	}
	g := grid{step: time.Hour}
	if to.Sub(from) > history.HourlySpan || from.Before(now.Add(-history.KeepHours)) {
		g.step = dayStep
	}
	g.from, g.to = from.UTC().Truncate(g.step), to.UTC().Truncate(g.step)
	if g.to.Before(to) {
		g.to = g.to.Add(g.step)
	}
	return g
}

// end 看到哪一刻：最后一格还没过完时到现在
func (g grid) end(now time.Time) time.Time {
	if g.to.After(now) {
		return now.UTC().Truncate(time.Second)
	}
	return g.to
}

// historySpan 响应里写的：存着的、一格多长、从哪一刻开始有数
func (s *Service) historySpan(clusterID, part string, g grid) model.HistorySpan {
	return model.HistorySpan{Source: model.HistoryStored, StepSeconds: int64(g.step / time.Second), DataFrom: s.dataFrom(clusterID, part)}
}

// periodCell 有数的一格：起点（Unix 秒）、其中几个小时有数、存着的内容（按小时的也写成一天的样子）
type periodCell struct {
	at    int64
	hours int
	stats history.DayStats
}

// cells 一份在这一段里有数的各格，从早到晚。没有合成一天的（今天、还没轮到的）由那天的各小时现合
func (s *Service) cells(ctx context.Context, clusterID, part string, g grid) ([]periodCell, error) {
	if g.step == time.Hour {
		return s.hourCells(ctx, clusterID, part, g)
	}
	rows, err := s.days.Load(ctx, clusterID, part, g.from, g.to)
	if err != nil {
		return nil, fmt.Errorf("读按天的统计: %w", err)
	}
	out, had := make([]periodCell, 0, len(rows)), map[int64]bool{}
	for i := range rows {
		r := &rows[i]
		if r.SourceRows <= 0 {
			continue
		}
		stats, err := unpack[history.DayStats](r.Payload)
		if err != nil {
			return nil, fmt.Errorf("解开 %s 的统计: %w", r.Day.Format(time.DateOnly), err)
		}
		had[r.Day.Unix()] = true
		out = append(out, periodCell{at: r.Day.Unix(), hours: r.Hours, stats: stats})
	}
	for _, at := range s.unmergedDays(clusterID, part, g, had) {
		from := time.Unix(at, 0).UTC()
		hours, err := s.repo.Load(ctx, clusterID, part, from, from.Add(dayStep))
		if err != nil {
			return nil, fmt.Errorf("读 %s 的各小时: %w", from.Format(time.DateOnly), err)
		}
		merged, err := statsOfDay(part, from, hours)
		if err != nil {
			return nil, err
		}
		if merged.hours > 0 {
			out = append(out, periodCell{at: at, hours: merged.hours, stats: merged.stats})
		}
	}
	slices.SortFunc(out, func(a, b periodCell) int { return cmp.Compare(a.at, b.at) })
	return out, nil
}

// hourCells 按小时的各格。旧取法的过期了也还留着，照读：字段只加不改
func (s *Service) hourCells(ctx context.Context, clusterID, part string, g grid) ([]periodCell, error) {
	rows, err := s.repo.Load(ctx, clusterID, part, g.from, g.to)
	if err != nil {
		return nil, fmt.Errorf("读按小时的统计: %w", err)
	}
	out := make([]periodCell, 0, len(rows))
	for i := range rows {
		if rows[i].SourceRows <= 0 { // 不知道有没有，不是没有
			continue
		}
		p, err := payloadOf(&rows[i])
		if err != nil {
			return nil, err
		}
		c := periodCell{at: rows[i].Hour.Unix(), hours: 1}
		if p.History != nil {
			c.stats.Machines, c.stats.Sites = p.History.Machines, p.History.Sites
		}
		if p.Traces != nil {
			for _, sv := range p.Traces.Services {
				c.stats.Services = append(c.stats.Services, history.ServiceDay{HourService: sv})
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// unmergedDays 这一段里有小时可合、又没有合成一天的各天
func (s *Service) unmergedDays(clusterID, part string, g grid, had map[int64]bool) (days []int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, st := range s.index[clusterID][part] {
		if d := dayStartOf(h); usable(part, st.scheme, st.sourceRows) && !had[d] && d >= g.from.Unix() && d < g.to.Unix() {
			had[d] = true
			days = append(days, d)
		}
	}
	return days
}

// dataFrom 这一份从哪一刻开始有数；还没有时为 nil
func (s *Service) dataFrom(clusterID, part string) *time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var hour, day int64
	for h, st := range s.index[clusterID][part] {
		if st.sourceRows > 0 && (hour == 0 || h < hour) {
			hour = h
		}
	}
	for d, st := range s.dayIndex {
		if d.clusterID == clusterID && d.part == part && st.sourceRows > 0 && (day == 0 || d.day < day) {
			day = d.day
		}
	}
	first := hour
	if day != 0 && (hour == 0 || day < dayStartOf(hour)) { // 那天的小时已经到期清掉：只说得出是那一天
		first = day
	}
	if first == 0 {
		return nil
	}
	at := time.Unix(first, 0).UTC()
	return &at
}
