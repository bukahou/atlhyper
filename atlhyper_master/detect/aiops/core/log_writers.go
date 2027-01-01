package core

import (
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// log_writers.go 集群的错误日志激增是谁写的。「比它自己平时多」只在刚变多的几分钟里成立，学成平时之后就看不出了，
// 所以记着：明显变多过、之后一直写着其中一大份的服务

const (
	// logWriterShare 占到全部错误日志这么多，才算主要是它写的
	logWriterShare = 0.2
	// logWriterLookback 激增开始之前这么久以内变多、之后一直写着一大份的也算：一个服务先多起来，过几分钟全集群的条数才够得上激增
	logWriterLookback = 30 * time.Minute
)

// logWriters 各集群各服务最近一次错误日志明显变多的时刻，与这一轮写着一大份的有哪几个
type logWriters struct {
	mu       sync.Mutex
	clusters map[string]*clusterLogWriters
}

type clusterLogWriters struct {
	raised map[string]time.Time // 服务实体键 → 最近一次比平时多的时刻；不再写着一大份的去掉
	mainly map[string]bool      // 这一轮占到 logWriterShare 的
}

// observe 收下一轮：anomalies 是基线检测的结果。日志这一路没采到、沿用上一份时占多少照旧
func (w *logWriters) observe(clusterID string, otel *cluster.OTelSnapshot, anomalies []*aiops.AnomalyResult, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.clusters[clusterID]
	if c == nil {
		c = &clusterLogWriters{raised: map[string]time.Time{}}
		if w.clusters == nil {
			w.clusters = map[string]*clusterLogWriters{}
		}
		w.clusters[clusterID] = c
	}
	if otel != nil && otel.LogsSummary != nil && !staleSignal(otel, cluster.OTelSignalLogs) {
		c.mainly = map[string]bool{}
		total, names := float64(otel.LogsSummary.SeverityCounts["ERROR"]), aiops.ServiceKeyIndexOf(otel)
		for _, e := range otel.LogsSummary.ServiceErrors {
			if e.Count > 0 && float64(e.Count) >= total*logWriterShare {
				c.mainly[names.ResolveReported(e.Namespace, e.Service, e.Environment).Key()] = true
			}
		}
	}
	for _, key := range baseline.ElevatedLogServices(anomalies) {
		c.raised[key] = now
	}
	for key := range c.raised {
		if !c.mainly[key] && c.raised[key] != now {
			delete(c.raised, key)
		}
	}
}

// since 从 from（按服务给）起明显变多过、之后一直写着一大份的服务，按键排
func (w *logWriters) since(clusterID string, from func(service string) time.Time) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.clusters[clusterID]
	if c == nil {
		return nil
	}
	var keys []string
	for key, at := range c.raised {
		if c.mainly[key] && !at.Before(from(key)) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// logSourcesOf 集群的错误日志激增现在从哪几个服务来：这一轮比自己平时多的，加上这一起激增前后多过、之后一直写着一大份的
func (e *engine) logSourcesOf(clusterID string, entries []aiops.StateMachineEntry) []string {
	sources := baseline.ElevatedLogServices(e.cachedAnomalies(clusterID))
	started := map[string]time.Time{} // 主体 → 这一轮异常的起点
	for i := range entries {
		if entries[i].EpisodeStartedAt != 0 {
			started[entries[i].SubjectKey] = time.Unix(entries[i].EpisodeStartedAt, 0)
		}
	}
	if spike, open := started[correlator.LogsGlobalKey]; open {
		sources = append(sources, e.logWriters.since(clusterID, func(service string) time.Time {
			if own, ok := started[service]; ok && own.Before(spike.Add(-logWriterLookback)) {
				return own.Add(-grouping.StartSkew) // 它自己那一起一直没好：从它出事起算
			}
			return spike.Add(-logWriterLookback)
		})...)
	}
	slices.Sort(sources)
	return slices.Compact(sources)
}

// linkLostFor 连着这么久认不出关系就不再归着：依据真的没了（Pod 换到了别的节点、照样坏），它自己另有原因。
// 与「后来才坏的自己说」同一个长短（aiops.RootLongBefore）
const linkLostFor = aiops.RootLongBefore

// holdLinks 已经归在一个源头下面、两边都还没好的，这一轮认不出它们的关系时照旧归着，满 linkLostFor 才放开。
// 集群错误日志归到写日志的服务的一直归着：比平时多只在刚变多时看得出来，学成平时之后认不出是必然的。
// 源头自己归到了别处的，跟着归过去
func (s *linkState) holdLinks(clusterID string, next map[string]grouping.Link, candidates []grouping.Candidate, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	open := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		open[c.IncidentID] = true
	}
	fresh := maps.Clone(next) // 只看这一轮归出来的：边补边看的话，A 归 B、B 又归 C 时，A 归到谁取决于先补了哪一个
	before, lost := s.lost[clusterID], map[string]time.Time{}
	for _, incidentID := range slices.Sorted(maps.Keys(s.current[clusterID])) {
		old := s.current[clusterID][incidentID]
		if _, linked := fresh[incidentID]; linked || !open[incidentID] || !open[old.RootIncidentID] {
			continue
		}
		if !slices.ContainsFunc(old.Path, func(step aiops.LinkPathStep) bool { return step.Edge == correlator.EdgeLogsFrom }) {
			since, ok := before[incidentID]
			if !ok {
				since = now
			}
			if now.Sub(since) >= linkLostFor {
				continue
			}
			lost[incidentID] = since
		}
		held := grouping.Link{RootIncidentID: old.RootIncidentID, Path: old.Path}
		if above, ok := fresh[old.RootIncidentID]; ok {
			held.RootIncidentID = above.RootIncidentID
			held.Path = joinPaths(old.Path, above.Path)
		}
		if held.RootIncidentID != incidentID { // 关系反过来了：听这一轮的
			next[incidentID] = held
		}
	}
	if s.lost == nil {
		s.lost = map[string]map[string]time.Time{}
	}
	s.lost[clusterID] = lost
}

// joinPaths 两段路接起来；接头是同一个对象时只留一个
func joinPaths(first, second []aiops.LinkPathStep) []aiops.LinkPathStep {
	if len(first) > 0 && len(second) > 0 && first[len(first)-1].EntityKey == second[0].EntityKey {
		second = second[1:]
	}
	return append(slices.Clone(first), second...)
}
