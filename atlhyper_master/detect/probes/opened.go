package probes

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// 「这个域名以前打没打开成功过」：第一次打开成功的时刻记在库里（记过就不再查），没记过的从历史里找。
// 历史每个集群整段看一次（主控启动后第一次用到时），之后靠每轮都在读的「最近几次」接着看；中间断了一阵就补查断掉的那一段

const (
	// latestCovers 两次读「最近几次」相隔不超过它，中间就不会漏：一次给最近 10 次，最密 30 秒一次，盖得住 5 分钟，再扣掉缓存与入库的延迟
	latestCovers = 3 * time.Minute
	// historyOverlap 补查时往前多查一段
	historyOverlap = 5 * time.Minute
	// historyRetry 没读到时隔多久再试；historyRetryOld Agent 太旧、不认得这个查询时隔多久再试
	historyRetry    = time.Minute
	historyRetryOld = time.Hour
	// historyGrace 一直读不到历史时，4xx 最多多久不下结论；过了就照没打开算（宁可多报，不能因为查不到历史就不报）
	historyGrace = 10 * time.Minute
)

// historyReading 历史读到没有
type historyReading int

const (
	historyRead    historyReading = iota // 读到了：没记过的就是没打开成功过
	historyUnread                        // 这一次没读到，先不下结论
	historyGivenUp                       // 读不到太久，或 Agent 太旧：4xx 照没打开算
)

// openedHistory 一个集群的历史看到哪了；只在内存里
type openedHistory struct {
	until       time.Time // 到这一刻为止的都看过、打开成功过的都记进库了；零 = 还没看过
	unreadSince time.Time // 连着没读到，从什么时候起；读到了为零
	retryAt     time.Time // 没读到时，下一次什么时候再试
	tooOld      bool      // Agent 不认得这个查询
}

func (h openedHistory) reading(now time.Time) historyReading {
	switch {
	case h.tooOld, !h.unreadSince.IsZero() && now.Sub(h.unreadSince) >= historyGrace:
		return historyGivenUp
	case !h.unreadSince.IsZero():
		return historyUnread
	}
	return historyRead
}

// rules 各域名的规则。latest 是刚读到的最近几次（缓存期内的也行）
// hosts 是还要另外知道的域名（最近没有探测、不在 latest 里的）
func (s *Service) rules(ctx context.Context, clusterID string, stored map[string]*database.ProbeTarget, latest map[string]*probe.HostLatest, hosts ...string) ruleSet {
	openedAt, history := s.firstOpened(ctx, clusterID, latest, hosts)
	failing := connectFailing(latest)
	rs := ruleSet{stored: stored, openedAt: openedAt, history: history, outside: s.confirmedOutside(ctx, clusterID), connectFailing: failing}
	rs.reach, rs.knowsReach = s.reachOf(ctx, clusterID, latest, failing)
	return rs
}

// ruleFor 一个域名的规则（曲线、口径只要它）：库里记过第一次打开成功的不用再问 Agent
func (s *Service) ruleFor(ctx context.Context, clusterID, host string, stored map[string]*database.ProbeTarget) rule {
	if openedAt, err := s.opened.List(ctx, clusterID); err == nil {
		if _, ok := openedAt[host]; ok && s.confirmedOutside(ctx, clusterID)[host] == nil {
			return ruleSet{stored: stored, openedAt: openedAt}.of(host)
		}
	}
	latest, err := s.latest(ctx, clusterID, stored)
	if err != nil {
		log.Warn("读最近几次探测失败，4xx 先不下结论", "cluster", clusterID, "host", host, "err", err)
		return ruleSet{stored: stored, history: historyUnread}.of(host)
	}
	return s.rules(ctx, clusterID, stored, latest, host).of(host)
}

// firstOpened 各域名第一次打开成功的时刻，与历史读到没有（没读到时，结果里没有的域名是不知道，不是没有过）
func (s *Service) firstOpened(ctx context.Context, clusterID string, latest map[string]*probe.HostLatest, hosts []string) (map[string]time.Time, historyReading) {
	now := s.now()
	recorded, err := s.opened.List(ctx, clusterID)
	if err != nil {
		log.Warn("读各域名第一次打开成功的时刻失败", "cluster", clusterID, "err", err)
		return seenOpened(latest, nil), s.noteUnread(clusterID, now, err)
	}
	if s.cmds == nil || allRecorded(recorded, latest, hosts) {
		return recorded, historyRead
	}

	s.historyMu.Lock()
	h := s.history[clusterID]
	s.historyMu.Unlock()
	found := seenOpened(latest, recorded)
	if h.until.IsZero() || now.Sub(h.until) > latestCovers {
		if now.Before(h.retryAt) {
			return merged(recorded, found), h.reading(now)
		}
		rows, err := s.openedInHistory(ctx, clusterID, h.until, now)
		if err != nil {
			log.Warn("从历史里查以前打没打开成功过失败", "cluster", clusterID, "err", err)
			return merged(recorded, found), s.noteUnread(clusterID, now, err)
		}
		for host, at := range rows {
			if old, ok := found[host]; !ok || at.Before(old) {
				found[host] = at
			}
		}
	}
	if len(found) > 0 {
		if err := s.opened.Save(ctx, clusterID, found); err != nil {
			// 没记下就不往前推进：下一次重查这一段
			log.Warn("记第一次打开成功的时刻失败", "cluster", clusterID, "err", err)
			return merged(recorded, found), historyRead
		}
	}
	s.historyMu.Lock()
	s.history[clusterID] = openedHistory{until: now}
	s.historyMu.Unlock()
	return merged(recorded, found), historyRead
}

func allRecorded(recorded map[string]time.Time, latest map[string]*probe.HostLatest, hosts []string) bool {
	for host := range latest {
		if _, ok := recorded[host]; !ok {
			return false
		}
	}
	for _, host := range hosts {
		if _, ok := recorded[host]; !ok {
			return false
		}
	}
	return true
}

// noteUnread 记下没读到，返回现在怎么算
func (s *Service) noteUnread(clusterID string, now time.Time, err error) historyReading {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	h := s.history[clusterID]
	if h.unreadSince.IsZero() {
		h.unreadSince = now
	}
	var agentErr *AgentQueryError
	h.tooOld = errors.As(err, &agentErr) && agentErr.Code == command.CodeInvalidParams
	h.retryAt = now.Add(historyRetry)
	if h.tooOld {
		h.retryAt = now.Add(historyRetryOld)
	}
	s.history[clusterID] = h
	return h.reading(now)
}

// openedInHistory 历史里各域名第一次打开成功的时刻：看过一部分的只查没看过的那一段
func (s *Service) openedInHistory(ctx context.Context, clusterID string, until, now time.Time) (map[string]time.Time, error) {
	since := command.MaxProbeSince
	if gap := (now.Sub(until) + historyOverlap).Round(time.Minute); !until.IsZero() && gap < since {
		since = gap
	}
	p := command.QueryProbesParams{SubAction: command.ProbesFirstOpened, TimeWindow: command.TimeWindow{Since: since.String()}}
	var rows []probe.FirstOpened
	if err := s.query(ctx, clusterID, p, 0, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		if at, err := time.Parse(time.RFC3339, r.At); err == nil {
			out[r.Host] = at
		}
	}
	return out, nil
}

// seenOpened 最近几次里打开成功过的域名：最早那次的时刻；known 里已有的不列
func seenOpened(latest map[string]*probe.HostLatest, known map[string]time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for host, l := range latest {
		if _, ok := known[host]; ok || l == nil {
			continue
		}
		for _, a := range l.Attempts { // 新 → 旧：留下最早的
			if !probe.Succeeded(a.StatusCode, a.ErrorType, probe.Expect2xx3xx) {
				continue
			}
			if at, err := time.Parse(time.RFC3339, a.At); err == nil {
				out[host] = at
			}
		}
	}
	return out
}

func merged(a, b map[string]time.Time) map[string]time.Time {
	out := make(map[string]time.Time, len(a)+len(b))
	for h, at := range a {
		out[h] = at
	}
	for h, at := range b {
		out[h] = at
	}
	return out
}
