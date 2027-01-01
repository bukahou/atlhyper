// atlhyper_master_v2/aiops/core/linker.go
// 拓扑归并在引擎里的一环：每轮评估之后，对本集群的活跃事件归组，与上一轮比较，
// 把变化（新归入 / 换源头 / 解除）落库并发给订阅者（通知模块据此抑制下游告警）
package core

import (
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// linkState 各集群当前有效的关联：clusterID → 受影响事件号 → 关联
type linkState struct {
	mu      sync.Mutex
	current map[string]map[string]aiops.IncidentLink
	lost    map[string]map[string]time.Time // 照旧归着的，从什么时候起认不出关系
}

// diff 用本轮归组结果替换某个集群的关联，返回变化（解除的 RootIncidentID 为空）。
// 只比较源头：路径每轮可能走出不同的等长分支，不算变化
func (s *linkState) diff(clusterID string, next map[string]grouping.Link, now time.Time) []aiops.IncidentLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		s.current = map[string]map[string]aiops.IncidentLink{}
	}
	previous := s.current[clusterID]
	updated := make(map[string]aiops.IncidentLink, len(next))
	var changes []aiops.IncidentLink

	for _, incidentID := range slices.Sorted(maps.Keys(next)) { // 按事件号的次序，不按映射的
		link := next[incidentID]
		if old, ok := previous[incidentID]; ok && old.RootIncidentID == link.RootIncidentID {
			updated[incidentID] = old
			continue
		}
		change := aiops.IncidentLink{ClusterID: clusterID, IncidentID: incidentID, RootIncidentID: link.RootIncidentID, NearIncidentID: link.NearIncidentID, Path: link.Path, At: now}
		updated[incidentID] = change
		changes = append(changes, change)
	}
	for _, incidentID := range slices.Sorted(maps.Keys(previous)) {
		if _, still := next[incidentID]; !still {
			changes = append(changes, aiops.IncidentLink{ClusterID: clusterID, IncidentID: incidentID, At: now})
		}
	}
	s.current[clusterID] = updated
	return changes
}

// rootOf 这一起现在归在哪个源头下；没有为空串
func (s *linkState) rootOf(incidentID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, links := range s.current {
		if link, ok := links[incidentID]; ok {
			return link.RootIncidentID
		}
	}
	return ""
}

// restore 启动时放入库里恢复的有效关联
func (s *linkState) restore(links []aiops.IncidentLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		s.current = map[string]map[string]aiops.IncidentLink{}
	}
	for _, link := range links {
		if s.current[link.ClusterID] == nil {
			s.current[link.ClusterID] = map[string]aiops.IncidentLink{}
		}
		s.current[link.ClusterID][link.IncidentID] = link
	}
}

// updateLinks 本轮评估之后对本集群的活跃事件归组，变化落库并发布。
// 候选 = 状态机的活跃条目 + 引擎外（告警条件、自带检测）开的、还在进行的事件（只能挂到别人下面）。
// 返回这一轮归并用到的（被连带对象接着用）；没有归并时为 nil
func (e *engine) updateLinks(clusterID string, subjects map[string]string, now time.Time) *linkRound {
	if e.sm == nil || e.incidentStore == nil || e.corr == nil {
		return nil
	}
	graph := e.corr.GetGraph(clusterID)
	if graph == nil {
		return nil
	}
	// 集群级的错误日志激增：经写这些日志的服务走到源头（只加在归并用的这一份图上）
	entries := e.sm.ActiveIncidents(clusterID)
	graph = correlator.WithLogSources(graph, e.logSourcesOf(clusterID, entries))
	graph = e.ended.leaveNodes(clusterID, graph)
	members := subjectMembers(graph, subjects)
	graph = e.tenants.link(clusterID, graph, members)
	candidates := linkCandidates(entries, members, now)
	candidates = append(candidates, externalCandidates(e.external.list(clusterID), members)...)
	// 计划内的中断不当源头、也不挂到别人下面：别的对象的故障挂过去就跟着不通知、不调查了。被连带的对象照常记
	unplanned := slices.DeleteFunc(slices.Clone(candidates), func(c grouping.Candidate) bool { return e.expected.has(c.IncidentID) })
	grouped := grouping.Group(unplanned, graph)
	certsUnderExpired(grouped, unplanned, e.external.list(clusterID))
	e.links.holdLinks(clusterID, grouped, unplanned, now)
	e.links.holdNear(clusterID, grouped, unplanned)
	round := &linkRound{graph: graph, candidates: candidates, links: grouped}
	changes := e.links.diff(clusterID, grouped, now)
	moved := e.links.moveNear(clusterID, grouped)
	subjectOf := make(map[string]string, len(candidates))
	for _, c := range candidates {
		subjectOf[c.IncidentID] = c.SubjectKey
	}
	for i := range changes {
		changes[i].Subject = subjectOf[changes[i].IncidentID]
	}
	for _, link := range moved {
		link.Subject = subjectOf[link.IncidentID]
		e.publishLink(link)
	}
	if len(changes) == 0 {
		return round
	}
	e.incidentStore.ApplyLinks(e.bgCtx, changes)
	for _, change := range changes {
		e.publishLink(change)
	}
	return round
}

// cachedAnomalies 这一轮的异常结果（评分之前缓存的那一份）
func (e *engine) cachedAnomalies(clusterID string) []*aiops.AnomalyResult {
	e.anomalyMu.RLock()
	defer e.anomalyMu.RUnlock()
	return e.anomalyCache[clusterID]
}

// subjectMembers 主体 → 成员实体：依赖图里的每个实体按主体归类；没有上级主体的实体，主体就是自己
func subjectMembers(graph *aiops.DependencyGraph, subjects map[string]string) map[string][]string {
	members := map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(graph.Nodes)) { // 成员的次序定了，走哪条等长的路才定得下来
		subject, ok := subjects[key]
		if !ok {
			subject = key
		}
		members[subject] = append(members[subject], key)
	}
	return members
}

// linkCandidates 状态机里的活跃条目 → 归组的输入。开始时刻取这一轮异常的起点
func linkCandidates(entries []aiops.StateMachineEntry, members map[string][]string, now time.Time) []grouping.Candidate {
	candidates := make([]grouping.Candidate, 0, len(entries))
	for _, entry := range entries {
		started := now
		switch {
		case entry.NoticedAt != 0:
			started = time.Unix(entry.NoticedAt, 0)
		case entry.EpisodeStartedAt != 0:
			started = time.Unix(entry.EpisodeStartedAt, 0)
		case len(entry.OccurrenceTimes) > 0:
			started = time.Unix(entry.OccurrenceTimes[len(entry.OccurrenceTimes)-1], 0)
		}
		candidates = append(candidates, grouping.Candidate{
			IncidentID: entry.IncidentID, SubjectKey: entry.SubjectKey, StartedAt: started,
			Risk: entry.LastRFinal, Members: members[entry.SubjectKey],
			WorsenedAt: time.Unix(max(started.Unix(), entry.WorsenedAt), 0),
		})
	}
	return candidates
}

// LinkedRoot 见 aiops.Engine
func (e *engine) LinkedRoot(incidentID string) string {
	return e.links.rootOf(incidentID)
}

// SubscribeLinks 订阅关联变化（须在 Start 之前调用）
func (e *engine) SubscribeLinks(fn func(aiops.IncidentLink)) {
	if fn != nil {
		e.linkSubscribers = append(e.linkSubscribers, fn)
	}
}

func (e *engine) publishLink(link aiops.IncidentLink) {
	for _, fn := range e.linkSubscribers {
		fn(link)
	}
}

// reloadLinks 启动时从库里恢复有效关联，并逐条发给订阅者（通知模块据此重建抑制）
func (e *engine) reloadLinks() {
	if e.incidentStore == nil {
		return
	}
	links := e.incidentStore.ActiveLinksWithSubjects(e.bgCtx)
	e.links.restore(links)
	for _, link := range links {
		e.publishLink(link)
	}
	if len(links) > 0 {
		log.Info("拓扑归并的关联已恢复", "count", len(links))
	}
}
