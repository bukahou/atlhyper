package incident

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// ActivityOf 事件实际出问题的几段：开始与每次复发各起一段，进入恢复观察止一段。
// 还在异常中的最后一段算到 now，失联关闭的算到关闭时刻。
// 没复发过的只有一段，时长沿用 durationS（同一个口径：开始 → 进入恢复观察 / 现在），不读时间线
func ActivityOf(inc aiops.Incident, timeline []*database.AIOpsIncidentTimeline, now time.Time) aiops.IncidentEpisodes {
	if inc.Recurrence == 0 {
		return aiops.IncidentEpisodes{LastActiveAt: inc.StartedAt, ActiveSeconds: max(inc.DurationS, 0), Episodes: 1}
	}
	sorted := make([]*database.AIOpsIncidentTimeline, len(timeline))
	copy(sorted, timeline)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Timestamp.Before(sorted[j].Timestamp) })

	out := aiops.IncidentEpisodes{LastActiveAt: inc.StartedAt, Episodes: 1}
	from, open := inc.StartedAt, true
	var total time.Duration
	for _, t := range sorted {
		switch {
		case t.EventType == aiops.TimelineRecurrence:
			if open { // 漏记了恢复：上一段算到复发为止
				total += t.Timestamp.Sub(from)
			}
			from, open = t.Timestamp, true
			out.LastActiveAt = t.Timestamp
			out.Episodes++
		case open && isRecoveryEntry(t) && !t.Timestamp.Before(from):
			total += t.Timestamp.Sub(from)
			open = false
		}
	}
	if open {
		end := now
		if inc.ResolvedAt != nil {
			end = *inc.ResolvedAt
		}
		if end.After(from) {
			total += end.Sub(from)
		}
	}
	out.ActiveSeconds = int64(total / time.Second)
	return out
}

// withActivity 列表里的每起补上出问题的几段：复发过的读一次它的时间线（只读复发过的，一页里通常只有几起）
func (s *Store) withActivity(ctx context.Context, list []*aiops.Incident, now time.Time) {
	for _, inc := range list {
		if inc.Recurrence == 0 {
			inc.IncidentEpisodes = ActivityOf(*inc, nil, now)
			continue
		}
		timeline, err := s.repo.GetTimeline(ctx, inc.ID)
		if err != nil {
			// 读不到时间线：时长沿用 durationS（开始 → 最后一次进入恢复观察），段数按复发次数
			log.Warn("读取事件时间线失败，出问题的时长沿用 durationS", "id", inc.ID, "err", err)
			inc.IncidentEpisodes = aiops.IncidentEpisodes{LastActiveAt: inc.StartedAt, ActiveSeconds: inc.DurationS, Episodes: inc.Recurrence + 1}
			continue
		}
		inc.IncidentEpisodes = ActivityOf(*inc, timeline, now)
	}
}
