// days.go 过完的一天由那天的各小时合成一行存下：小时到期清掉之后，长的时间范围看这里。只读写本机的库，不向 Station 要。

package hourstats

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

const daySeconds = int64(24 * time.Hour / time.Second)

// dayStartOf 这个时刻在哪一天（那天 UTC 0 点）
func dayStartOf(at int64) int64 { return at - at%daySeconds }

// daySchemeOf 按天的一份现在是哪一版：各小时的取法与合成一天的算法，哪一样变了都要重合
func daySchemeOf(part string) int { return schemeOf(part)*1000 + history.DayScheme }

// storedDay 存着的一天是哪个集群的哪一份
type storedDay struct {
	clusterID, part string
	day             int64
}

// rememberDay 记下存着的一天（调用方持有 s.mu）
func (s *Service) rememberDay(k database.DayStatsKey) {
	s.dayIndex[storedDay{k.ClusterID, k.Part, k.Day.Unix()}] = stored{k.Scheme, k.SourceRows}
}

// usable 能拿来合成一天的小时：现在这一版取法的、有数的
func usable(part string, scheme int, sourceRows int64) bool {
	return scheme == schemeOf(part) && sourceRows > 0
}

// mergeNextDay 把最近一个该合的整天合成一行存下；没有该合的为假。
// 没合成的记下，下一次核对之后再试：⛔ 不因为一天合不成就不备别的
func (s *Service) mergeNextDay(ctx context.Context, clusterID string, sig signal, done *check) bool {
	part, day, ok := s.dayToMerge(clusterID, sig, done)
	if !ok {
		return false
	}
	if err := s.mergeDay(ctx, clusterID, part, day); err != nil {
		done.stuck[day] = true
		log.Warn("按天的统计没有合成，过一会儿再试", "cluster", clusterID, "what", part, "day", time.Unix(day, 0).UTC().Format(time.DateOnly), "err", err)
	}
	return true
}

// dayToMerge 该合哪一份的哪一天，从最近的往前：那天已经过完、没有还要备的小时，没存过，或各小时的行数之和比存的时候多（晚到的、后来补上的）。
// 和变少是小时到期清掉了，不动
func (s *Service) dayToMerge(clusterID string, sig signal, done *check) (part string, day int64, ok bool) {
	waiting := map[int64]bool{}
	for h := range done.need {
		waiting[dayStartOf(h)] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range sig.parts {
		if !slices.Contains(longParts, p) {
			continue
		}
		rows := map[int64]int64{}
		for h, st := range s.index[clusterID][p] {
			if usable(p, st.scheme, st.sourceRows) {
				rows[dayStartOf(h)] += st.sourceRows
			}
		}
		for d, n := range rows {
			if d+daySeconds > done.until.Unix() || waiting[d] || done.stuck[d] || ok && d <= day {
				continue
			}
			had, stored := s.dayIndex[storedDay{clusterID, p, d}]
			if !stored || n > had.sourceRows || n == had.sourceRows && had.scheme != daySchemeOf(p) {
				part, day, ok = p, d, true
			}
		}
	}
	return part, day, ok
}

// mergeDay 合出一份的一天存下
func (s *Service) mergeDay(ctx context.Context, clusterID, part string, day int64) error {
	from := time.Unix(day, 0).UTC()
	hours, err := s.repo.Load(ctx, clusterID, part, from, from.Add(24*time.Hour))
	if err != nil {
		return fmt.Errorf("读这一天的各小时: %w", err)
	}
	row, err := dayRowOf(database.DayStatsKey{ClusterID: clusterID, Part: part, Day: from, Scheme: daySchemeOf(part)}, hours)
	if err != nil {
		return err
	}
	row.ComputedAt = s.now()
	if err := s.days.Save(ctx, []database.DayStatsRow{row}); err != nil {
		return fmt.Errorf("存按天的统计: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberDay(row.DayStatsKey)
	return nil
}

// dayRowOf 各小时（从早到晚）合成一天的一行
func dayRowOf(key database.DayStatsKey, hours []database.HourStatsRow) (database.DayStatsRow, error) {
	merged, err := statsOfDay(key.Part, key.Day, hours)
	if err != nil {
		return database.DayStatsRow{}, err
	}
	key.Hours, key.SourceRows = merged.hours, merged.sourceRows
	payload, err := pack(merged.stats)
	if err != nil {
		return database.DayStatsRow{}, fmt.Errorf("压缩按天的统计: %w", err)
	}
	return database.DayStatsRow{DayStatsKey: key, Payload: payload}, nil
}

// mergedDay 一天合出来的，与它由几个小时、一共多少行得出
type mergedDay struct {
	stats      history.DayStats
	hours      int
	sourceRows int64
}

// statsOfDay 一份的各小时（从早到晚）合成一天；用不上的小时不算
func statsOfDay(part string, day time.Time, hours []database.HourStatsRow) (out mergedDay, err error) {
	var machines []history.MachineHour
	var sites []history.SiteHour
	var services [][]apm.HourService
	for i := range hours {
		h := &hours[i]
		if !usable(part, h.Scheme, h.SourceRows) {
			continue
		}
		out.hours++
		out.sourceRows += h.SourceRows
		p, err := payloadOf(h)
		if err != nil {
			return mergedDay{}, err
		}
		if p.History != nil {
			machines = append(machines, p.History.Machines...)
			sites = append(sites, p.History.Sites...)
		}
		if part == apm.HourPartServices { // 这一小时一个服务都没有也要占一格：忙闲里算 0
			var one []apm.HourService
			if p.Traces != nil {
				one = p.Traces.Services
			}
			services = append(services, one)
		}
	}
	at := day.Unix()
	servicesOfDay, err := history.ServicesOfDay(at, services)
	if err != nil {
		return mergedDay{}, fmt.Errorf("合成一天: %w", err)
	}
	out.stats = history.DayStats{Machines: history.MachinesOfDay(at, machines), Sites: history.SitesOfDay(at, sites), Services: servicesOfDay}
	return out, nil
}

// payloadOf 解开一个小时存着的；没有内容的是空的
func payloadOf(h *database.HourStatsRow) (p hourPayload, err error) {
	if len(h.Payload) == 0 {
		return p, nil
	}
	if p, err = unpack[hourPayload](h.Payload); err != nil {
		return p, fmt.Errorf("解开 %s 的统计: %w", h.Hour.Format(time.RFC3339), err)
	}
	return p, nil
}
