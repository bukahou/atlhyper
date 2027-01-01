package errorgroups

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

const (
	// recentKeep 内存里留多久的刷新结果（告警条件数次数最长看 1 小时）
	recentKeep = time.Hour
	// recentStale 「已刷新到」比现在早这么多以上就不给次数（Agent 离线、刷新停了）；正常时晚 refreshLag 加不到一分钟
	recentStale = refreshLag + 3*refreshEvery
)

type recentEntry struct {
	service, namespace string
	count              int64
}

// recentChunk 一次刷新的一段 [start, end) 里各种错误的次数
type recentChunk struct {
	start, end time.Time
	counts     map[string]recentEntry // 指纹 → 次数与所属服务
}

// recentLog 一个集群最近的刷新结果；since 之前没有（刚启动或中间断过）
type recentLog struct {
	since, until time.Time
	chunks       []recentChunk
}

// recordRecent 刷新成功后记下这一段各种错误的次数；和上一段接不上（中间有一段没查）时从这一段重新算；丢掉超过 recentKeep 的。
// 每一种同时记在旧指纹下（几个命名空间 / 环境的合起来）：盯着旧指纹的告警条件读到的与分法改之前一样。
// 按日志里的异常类型分出来的，其中类型来自日志的次数再记在拆之前那一种（异常类型为空）的指纹与旧指纹下：盯着它的条件读数与拆之前一样
func (s *Service) recordRecent(clusterID string, start, end time.Time, groups []apm.ErrorGroupStat) {
	c := recentChunk{start: start, end: end, counts: make(map[string]recentEntry, 2*len(groups))}
	add := func(fp string, g *apm.ErrorGroupStat, n int64) {
		e, seen := c.counts[fp]
		if !seen {
			e.service, e.namespace = g.Service, g.Namespace
		}
		e.count += n
		c.counts[fp] = e
	}
	for i := range groups {
		g := &groups[i]
		add(Fingerprint(g.ErrorGroupKey), g, g.Count)
		add(LegacyFingerprint(g.ErrorGroupKey), g, g.Count)
		if k, ok := splitKey(g); ok {
			add(Fingerprint(k), g, g.TypeFromLogs)
			add(LegacyFingerprint(k), g, g.TypeFromLogs)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.recent[clusterID]
	if l == nil || !l.until.Equal(start) {
		l = &recentLog{since: start}
		s.recent[clusterID] = l
	}
	l.chunks, l.until = append(l.chunks, c), end
	cut := end.Add(-recentKeep)
	i := 0
	for i < len(l.chunks) && !l.chunks[i].end.After(cut) {
		i++
	}
	if i > 0 {
		l.chunks = append([]recentChunk(nil), l.chunks[i:]...)
		l.since = l.chunks[0].start
	}
}

// RecentErrorCount 一种错误在「已刷新到」之前 window 里出现的次数（每分钟刷新，比现在晚约 2 分钟）。
// 覆盖不到整个 window（刚启动、中间断过）或刷新停了时 ok = false；这段时间没出现时是 0，服务取库里记的；库里也没有这一种时 ok = false；
// 库里这一种是按旧分法记的（分法变了以后没再出现）时 ok = false、Regrouped = true：现在的分法可能再也算不出这个指纹，读成 0 会让条件安静地失效
func (s *Service) RecentErrorCount(ctx context.Context, clusterID, fingerprint string, window time.Duration) (model.ErrorRecentCount, bool, error) {
	var out model.ErrorRecentCount
	s.mu.Lock()
	l := s.recent[clusterID]
	if l == nil || s.now().Sub(l.until) > recentStale || l.until.Add(-window).Before(l.since) {
		s.mu.Unlock()
		return out, false, nil
	}
	from, found := l.until.Add(-window), false
	for _, c := range l.chunks {
		if !c.end.After(from) {
			continue
		}
		if e, ok := c.counts[fingerprint]; ok {
			out.Service, out.Namespace, out.Count, found = e.service, e.namespace, out.Count+e.count, true
		}
	}
	s.mu.Unlock()
	if found {
		return out, true, nil
	}
	st, ok, err := s.storedOrSuccessor(ctx, clusterID, fingerprint)
	if err != nil {
		return out, false, err
	}
	if !ok {
		return out, false, nil
	}
	out.Service, out.Namespace = st.Service, st.Namespace
	if Regrouped(st) {
		out.Regrouped = true
		return out, false, nil
	}
	return out, true, nil
}

// Regrouped 库里这一种是按现在的分法算不出来的旧分法记下的：分法版本低于 apm.ErrorGroupLegacyScheme（加分法版本之前记的为 0）。
// 第 3 版记下的指纹就是现在的旧指纹（LegacyFingerprint），按它仍认得出现在分成的几种，不算
func Regrouped(g *database.ErrorGroup) bool {
	return g != nil && g.Scheme < apm.ErrorGroupLegacyScheme
}

// maxSuccessors 一种旧分法的错误最多认几种现在分成的（命名空间 × 环境）
const maxSuccessors = 50

// storedOrSuccessor 库里这个指纹的那一行；没有时（分法改之前那一行已过保留期）取旧指纹是它的、最近出现的那一种；
// 再没有时（异常类型为空的那一行已过保留期）按从它分出来的几种认出它（splitParent）。都没有时 found = false
func (s *Service) storedOrSuccessor(ctx context.Context, clusterID, fingerprint string) (*database.ErrorGroup, bool, error) {
	st, ok, err := s.repo.GetGroup(ctx, clusterID, fingerprint)
	if err != nil {
		return nil, false, fmt.Errorf("读错误种类: %w", err)
	}
	if ok {
		return st, true, nil
	}
	next, err := s.repo.ListSuccessors(ctx, clusterID, fingerprint, 1)
	if err != nil {
		return nil, false, fmt.Errorf("读旧指纹分成的几种: %w", err)
	}
	if len(next) == 0 {
		return s.splitParent(ctx, clusterID, fingerprint)
	}
	return next[0], true, nil
}

// ErrorCountSeries 一种错误在 [from, to) 里按 step 分桶的次数（告警条件回放用）。
// 没有这一种时返回 model.ErrErrorGroupNotFound；Agent 没按要求的宽度分桶（旧版 Agent）时返回错误
func (s *Service) ErrorCountSeries(ctx context.Context, clusterID, fingerprint string, from, to time.Time, step time.Duration) (*model.ErrorCountSeries, error) {
	if !model.ValidErrorFingerprint(fingerprint) {
		return nil, model.ErrErrorGroupNotFound
	}
	ref, err := s.lookupKey(ctx, clusterID, fingerprint, from, to)
	if err != nil {
		return nil, err
	}
	stepSeconds := int(step / time.Second)
	// 旧指纹（条件是分法加命名空间与环境之前建的）：几个命名空间 / 环境的合起来，与改之前读到的一样。
	// 异常类型为空的那一种：错误类型只认 span 事件（按日志里的异常类型分出去的也算回来），与 RecentErrorCount 记的同一个口径
	p := ref.groupParams(command.QueryTracesParams{TimeWindow: windowParams(from, to), Series: true, Samples: 1, StepSeconds: stepSeconds})
	p.EventTypesOnly = ref.key.ErrorType == ""
	res, err := s.query.errorGroups(ctx, clusterID, p, pageCacheTTL)
	if err != nil {
		return nil, err
	}
	if res.StepSeconds != stepSeconds {
		return nil, fmt.Errorf("Station 没按 %d 秒分桶（收到 %d 秒），要升级那边的 Station 或 v3 的 Agent", stepSeconds, res.StepSeconds)
	}
	out := &model.ErrorCountSeries{From: res.From, StepSeconds: res.StepSeconds}
	if g, ok := ref.pick(res.Groups); ok && len(g.Buckets) > 0 {
		out.Buckets = g.Buckets
	} else {
		out.Buckets = make([]int64, bucketsBetween(res.From, res.To, res.StepSeconds))
	}
	return out, nil
}
