package probes

import (
	"context"
	"maps"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// answered.go 每个对外域名从里面有没有过回应（哪怕是 4xx、5xx）：有过就说明到得了它，之后连不上是真的坏了。
// 每轮从最近几次里记；记过之前的（刚升级上来、正好连不上的）从历史里补查一次。

// answeredBucket 从历史里补查时一格多长：只看有没有，格子越粗越省
const answeredBucket = 4 * time.Hour

// WithReach 接上「谁有过回应」与「谁确认过从外面打得开」；不接时连不上一律算打不开
func (s *Service) WithReach(answered database.ProbeOpenedRepository, outside database.ProbeOutsideRepository) *Service {
	s.answered, s.outside = answered, outside
	return s
}

// reach 一个集群各域名从里面到不到得了
type reach struct {
	answered map[string]time.Time
	unread   map[string]bool // 连不上、以前有没有过回应没查到
}

// reachOf failing 是最近一次没连上的域名
func (s *Service) reachOf(ctx context.Context, clusterID string, latest map[string]*probe.HostLatest, failing map[string]bool) (reach, bool) {
	if s.answered == nil {
		return reach{}, false
	}
	recorded, err := s.answered.List(ctx, clusterID)
	if err != nil {
		log.Warn("读各域名第一次有回应的时刻失败", "cluster", clusterID, "err", err)
		return reach{unread: failing}, true
	}
	found := map[string]time.Time{}
	for host, l := range latest {
		if _, ok := recorded[host]; ok || l == nil {
			continue
		}
		for _, a := range l.Attempts { // 新 → 旧：留下最早的
			if at, err := time.Parse(time.RFC3339, a.At); err == nil && a.StatusCode > 0 {
				found[host] = at
			}
		}
	}
	out := reach{unread: map[string]bool{}}
	unsure := map[string]bool{}
	for host := range failing {
		_, before := recorded[host]
		if _, now := found[host]; !before && !now && !s.reachChecked(clusterID, host) {
			unsure[host] = true
		}
	}
	givenUp := map[string]time.Time{}
	if len(unsure) > 0 {
		rows, err := s.answeredInHistory(ctx, clusterID)
		switch waited := s.reachUnreadFor(clusterID, err != nil); {
		case err != nil && waited >= historyGrace: // 一直查不到：当有过回应，宁可多报
			for host := range unsure {
				givenUp[host] = s.now()
			}
		case err != nil:
			log.Warn("从历史里查以前有没有过回应失败，连不上的先不下结论", "cluster", clusterID, "err", err)
			out.unread = unsure
		}
		for host := range unsure {
			if at, ok := rows[host]; ok {
				found[host] = at
			} else if err == nil {
				s.noteReachChecked(clusterID, host)
			}
		}
	}
	if len(found) > 0 {
		if err := s.answered.Save(ctx, clusterID, found); err != nil {
			log.Warn("记第一次有回应的时刻失败，下一轮再记", "cluster", clusterID, "err", err)
		}
	}
	out.answered = maps.Clone(recorded)
	if out.answered == nil {
		out.answered = map[string]time.Time{}
	}
	maps.Copy(out.answered, found)
	maps.Copy(out.answered, givenUp)
	return out, true
}

// reachUnreadFor 连着多久没查到历史；查到了清掉，为 0
func (s *Service) reachUnreadFor(clusterID string, failed bool) time.Duration {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	if !failed {
		delete(s.reachUnreadSince, clusterID)
		return 0
	}
	if s.reachUnreadSince == nil {
		s.reachUnreadSince = map[string]time.Time{}
	}
	if s.reachUnreadSince[clusterID].IsZero() {
		s.reachUnreadSince[clusterID] = s.now()
	}
	return s.now().Sub(s.reachUnreadSince[clusterID])
}

// answeredInHistory 还留着的探测历史里有过回应的域名
func (s *Service) answeredInHistory(ctx context.Context, clusterID string) (map[string]time.Time, error) {
	if s.cmds == nil {
		return nil, nil
	}
	p := command.QueryProbesParams{SubAction: command.ProbesBars, BucketSeconds: int(answeredBucket / time.Second), TimeWindow: command.TimeWindow{Since: command.MaxProbeSince.String()}}
	var rows []probe.HostBuckets
	if err := s.query(ctx, clusterID, p, 0, &rows); err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, row := range rows {
		for _, b := range row.Buckets {
			at, err := time.Parse(time.RFC3339, b.At)
			if old, ok := out[row.Host]; err == nil && b.Class2+b.Class3+b.Class4+b.Class5 > 0 && (!ok || at.Before(old)) {
				out[row.Host] = at
			}
		}
	}
	return out, nil
}

// reachChecked 这个域名的历史查过了、没有过回应：之后有了回应会从最近几次里看到，不用再查
func (s *Service) reachChecked(clusterID, host string) bool {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	return s.checked[clusterID][host]
}

func (s *Service) noteReachChecked(clusterID, host string) {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	if s.checked == nil {
		s.checked = map[string]map[string]bool{}
	}
	if s.checked[clusterID] == nil {
		s.checked[clusterID] = map[string]bool{}
	}
	s.checked[clusterID][host] = true
}
