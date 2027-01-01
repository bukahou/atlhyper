// refresh.go 重算容量预测与资源建议：定时把各集群算一遍，查看时给单个对象现算。

package capacity

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

func (s *Service) refreshAll() {
	agents, err := s.clusters.ListAgents()
	if err != nil {
		log.Warn("读集群列表失败，这一轮容量不算", "err", err)
		return
	}
	seen := map[string]bool{}
	for _, a := range agents {
		if a.ClusterID == "" || seen[a.ClusterID] {
			continue
		}
		seen[a.ClusterID] = true
		ctx, cancel := context.WithTimeout(s.ctx, 3*s.cfg.CmdTimeout)
		if err := s.Refresh(ctx, a.ClusterID); err != nil {
			log.Warn("容量计算失败", "cluster", a.ClusterID, "err", err)
		}
		cancel()
	}
}

// freshEntry 这一轮新取到的一个对象
type freshEntry struct {
	item   model.CapacityForecast
	points []model.CapacityPoint
}

// Refresh 算一个集群：每天的最大值并进历史 → 预测；实际用量 + 快照 → 申请的和实际用的。
// 取不到 Agent 的数据、或取到的被截断时，已有的历史照旧，不删任何预测（宁可旧，不丢）
func (s *Service) Refresh(ctx context.Context, clusterID string) error {
	now, today := s.now().UTC(), s.today()
	snap, _ := s.snaps.GetSnapshot(clusterID)

	fresh := map[string]freshEntry{}
	var daily metrics.CapacityDaily
	dailyErr := s.query(ctx, clusterID, command.MetricsCapacityDaily, dailySince, &daily)
	if dailyErr != nil {
		log.Warn("取每天的最大用量失败，沿用已有的历史", "cluster", clusterID, "err", dailyErr)
	} else {
		if daily.Truncated {
			log.Warn("每天的最大用量到了 Station 的行数上限，后面的节点 / PVC 这一轮没有新数据，也不删它们的预测", "cluster", clusterID, "nodes", len(daily.Nodes), "volumes", len(daily.Volumes))
		}
		collectDaily(fresh, &daily, s.knownDisks(ctx, clusterID))
	}
	if e, ok := podSlotsToday(snap, today); ok {
		fresh[e.item.Key] = e
	}

	existing, err := s.repo.List(ctx, clusterID, kindForecast)
	if err != nil {
		return fmt.Errorf("读已有的预测: %w", err)
	}
	old := map[string]model.CapacityForecastDetail{}
	for _, r := range existing {
		var d model.CapacityForecastDetail
		if err := json.Unmarshal([]byte(r.ResultJSON), &d); err != nil {
			log.Warn("库里的预测解析失败，重新累积", "cluster", clusterID, "key", r.Key, "err", err)
			continue
		}
		old[r.Key] = d
	}

	keys := map[string]bool{}
	for k := range fresh {
		keys[k] = true
	}
	for k := range old {
		keys[k] = true
	}
	stale := today.AddDate(0, 0, -staleDays).Format(dayLayout)
	// 只有这一轮完整取到了每天的最大用量，「没有新数据」才说明对象真的不在了（取失败、被截断时没取到的不算）
	complete := dailyErr == nil && !daily.Truncated
	for key := range keys {
		f, hasFresh := fresh[key]
		prev, hasOld := old[key]
		item, history := s.merged(f, hasFresh, prev, today)
		if !hasFresh && complete && (len(history) == 0 || history[len(history)-1].Day < stale) {
			if err := s.repo.Delete(ctx, clusterID, kindForecast, key); err != nil {
				return fmt.Errorf("删过期的预测 %s: %w", key, err)
			}
			s.disks.set(clusterID, key, nil)
			continue
		}
		if !hasOld && len(history) == 0 {
			continue
		}
		detail := forecastOf(item, history, today, s.cfg.Params, nil)
		detail.ComputedAt = now.Format(time.RFC3339)
		if err := s.saveForecast(ctx, clusterID, key, now, detail); err != nil {
			return err
		}
	}

	var usage []metrics.ContainerUsage
	if err := s.query(ctx, clusterID, command.MetricsCapacityUsage, time.Duration(s.cfg.Params.UsageWindowDays)*24*time.Hour, &usage); err != nil {
		log.Warn("取实际用量失败，「申请的和实际用的」沿用上一次的结果", "cluster", clusterID, "err", err)
		return nil
	}
	if snap == nil {
		return nil
	}
	idx := indexWorkloads(snap)
	rs, throttled := rightsize(idx, usage, s.cfg.Params, planable), throttledNow(idx, usage)
	rs.ComputedAt = now.Format(time.RFC3339)
	throttled.ComputedAt = rs.ComputedAt
	return s.save(ctx, clusterID, kindRightsizing, rightsizingKey, now, rightsizingRecord{CapacityRightsizing: rs, Version: rightsizingVersion, Throttled: &throttled})
}

// merged 一项预测的对象与历史：这一轮取到了新数就并进已有的历史（对象的容量、用量取新的），没取到只有已有的
func (s *Service) merged(f freshEntry, hasFresh bool, prev model.CapacityForecastDetail, today time.Time) (model.CapacityForecast, []model.CapacityPoint) {
	item := f.item
	if !hasFresh {
		item = prev.Item
	}
	return item, mergeHistory(prev.History, f.points, today, s.cfg.Params.HistoryDays)
}

// RefreshForecast 见 Capacity：只重算、改写这一项（别的项与「申请的和实际用的」不动，也不删任何项）。
// 集群申请量看快照；节点内存、各块盘、存储卷经 Agent 取每天的最大值 —— 同一集群 manualReuse 内的几次重算共用一次查询结果，
// 同时来的只发一条（挡住反复触发 ClickHouse 查询）；取不到时返回错误，已有的结果不动
func (s *Service) RefreshForecast(ctx context.Context, clusterID, key string) (*model.CapacityForecastDetail, error) {
	r, err := s.repo.Get(ctx, clusterID, kindForecast, key)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, model.ErrCapacityNotFound
	}
	var prev model.CapacityForecastDetail
	if err := json.Unmarshal([]byte(r.ResultJSON), &prev); err != nil {
		return nil, fmt.Errorf("解析预测 %s: %w", key, err)
	}
	now, today := s.now().UTC(), s.today()
	f, hasFresh, err := s.freshOf(ctx, clusterID, prev.Item.Kind, key, today)
	if err != nil {
		return nil, err
	}
	item, history := s.merged(f, hasFresh, prev, today)
	detail := forecastOf(item, history, today, s.cfg.Params, nil)
	detail.ComputedAt = now.Format(time.RFC3339)
	if err := s.saveForecast(ctx, clusterID, key, now, detail); err != nil {
		return nil, err
	}
	snap, _ := s.snaps.GetSnapshot(clusterID)
	detail = s.withLive(detail, snap)
	s.withEarlier(ctx, clusterID, &detail)
	return &detail, nil
}

// freshOf 手动重算一项要的新数；第二个返回值为假表示这次没有它的新数（对象不在了，或 Agent 的结果被截断）
func (s *Service) freshOf(ctx context.Context, clusterID, kind, key string, today time.Time) (freshEntry, bool, error) {
	if kind == model.CapacityKindPodSlots {
		snap, _ := s.snaps.GetSnapshot(clusterID)
		e, ok := podSlotsToday(snap, today)
		return e, ok, nil
	}
	var daily metrics.CapacityDaily
	params := command.QueryMetricsParams{SubAction: command.MetricsCapacityDaily, Since: dailySince.String()}
	if err := s.manual.RunInto(ctx, clusterID, command.ActionQueryMetrics, params, manualReuse, &daily); err != nil {
		return freshEntry{}, false, err
	}
	fresh := map[string]freshEntry{}
	collectDaily(fresh, &daily, s.knownDisks(ctx, clusterID))
	f, ok := fresh[key]
	return f, ok, nil
}

// knownDisks 已经存着的各块盘，按键排
func (s *Service) knownDisks(ctx context.Context, clusterID string) []model.CapacityForecast {
	rows := s.disks.of(ctx, s, clusterID)
	out := make([]model.CapacityForecast, 0, len(rows))
	for _, key := range slices.Sorted(maps.Keys(rows)) {
		out = append(out, rows[key].Item)
	}
	return out
}

func (s *Service) saveForecast(ctx context.Context, clusterID, key string, at time.Time, detail model.CapacityForecastDetail) error {
	if err := s.save(ctx, clusterID, kindForecast, key, at, detail); err != nil {
		return err
	}
	s.disks.set(clusterID, key, &detail)
	return nil
}

func (s *Service) save(ctx context.Context, clusterID, kind, key string, at time.Time, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("序列化 %s/%s: %w", kind, key, err)
	}
	if err := s.repo.Upsert(ctx, &database.CapacityResult{ClusterID: clusterID, Kind: kind, Key: key, ComputedAt: at, ResultJSON: string(b)}); err != nil {
		return fmt.Errorf("保存 %s/%s: %w", kind, key, err)
	}
	return nil
}
