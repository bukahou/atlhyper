// one_cause.go 一个原因弄坏一片（detect/aiops/onecause）在引擎里的一环：每轮归并之后，把开着的事件交给它看，
// 该合成一件的改归到同一组，落库并发给订阅者（列表、通知、调查都按组走）
package core

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/onecause"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/model_v3/cluster"
)

const (
	// oftenTimes 一个对象七天里坏过这么多次以上，算平时就常常坏。平均一天不到一次的二十个对象，碰巧三处在两分钟里一起坏，大约一年一回
	oftenTimes  = 5
	oftenWithin = 7 * 24 * time.Hour
	// latelyTimes 最近一天里就坏过这么多次以上，也算：刚装上几天、或最近才开始抖的，一周的次数还没攒够
	latelyTimes  = 3
	latelyWithin = 24 * time.Hour
	// answersKept 刚发布过没有、平时常不常坏，问过之后这么久不再查库
	answersKept = time.Minute
	// firstLook 刚开始看这个集群（或断了一阵又回来）的这么久里，看不出从什么时候坏起的都写成现在：不能当成一起坏的
	firstLook = time.Minute
	// lookGap 多久没有快照算断过
	lookGap = 5 * time.Minute
	// openedSettles 开立之后先等这么久再定要不要自动调查：一起坏的几起是一条一条发出来的
	openedSettles = 5 * time.Second
)

// entryComponents 从外面进来经过哪些组件；src 为 nil 时不按它合
type entryComponents struct{ src aiops.EntryComponentSource }

// SetEntryComponents 见 aiops.Engine
func (e *engine) SetEntryComponents(src aiops.EntryComponentSource) { e.entries.src = src }

// updateOneCause 这一轮开着的事件里有没有该合成一件的；changed 是这次改了归属的几起
func (e *engine) updateOneCause(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, now time.Time) {
	if e.sm == nil || e.incidentStore == nil || e.coGroups == nil {
		return
	}
	since := e.oneCause.look(clusterID, now)
	e.oneCause.noteNodes(clusterID, snap.Nodes, since, now)
	open := e.openForOneCause(ctx, clusterID, snap, subjects, since)
	if len(open) < 2 {
		return
	}
	around := e.aroundOneCause(ctx, clusterID, open)
	e.oneCause.wait(onecause.Company(open, now))
	for _, g := range onecause.Decide(open, around, now) {
		rule := e.oneCauseRule(ctx, clusterID, snap, subjects, g, open)
		changed := e.coGroups.Gather(g.ID, rule, g.Members, now)
		if len(changed) == 0 {
			continue
		}
		log.Info("一起坏的合成一件", "cluster", clusterID, "kind", g.Kind, "group", g.ID, "component", g.Component, "assigned", changed)
		e.incidentStore.ApplyCoGroup(ctx, g.ID, changed)
		for _, id := range e.coGroups.GroupMembers(g.ID) { // 一组只有一条规则：这一轮没算进来的（正在恢复的、跟着别处来的）也换成新的
			e.incidentStore.ApplyCoGroupRule(ctx, id, rule)
		}
		for _, id := range changed {
			i := slices.IndexFunc(open, func(inc onecause.Incident) bool { return inc.ID == id })
			e.publishCoGroup(aiops.IncidentCoGroupMember{ClusterID: clusterID, IncidentID: id, GroupID: g.ID, Subject: open[i].Subject, Rule: rule})
		}
	}
}

// oneCauseRule 这一件记成什么规则。人没多没少的照旧，不因为后来的快照里少了一条调用就改说法
func (e *engine) oneCauseRule(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, g onecause.Group, open []onecause.Incident) string {
	had, same := "", true
	for _, id := range g.Members {
		group, rule := e.coGroups.Member(id)
		same, had = same && group == g.ID, rule
	}
	if same && cogroup.KindOf(had) == g.Kind {
		return had
	}
	if shared := e.blames.sharedOf(g.Blamed, open); shared != nil {
		return cogroup.OneCauseRule(g.Kind, shared)
	}
	if ns, typ, name := aiops.SplitEntityKey(g.Component); name != "" {
		return cogroup.OneCauseRule(g.Kind, &aiops.SharedObject{Kind: typ, Namespace: ns, Name: name})
	}
	var inside []onecause.Incident
	for _, inc := range open {
		if slices.Contains(g.Members, inc.ID) && !inc.Logs { // 全集群的错误日志多了是跟着来的；打不开的入口也算一处，它背后的在别处时共同点就不成立
			inside = append(inside, inc)
		}
	}
	return cogroup.OneCauseRule(g.Kind, e.sharedBy(ctx, clusterID, snap, subjects, inside))
}

// openForOneCause 状态机与引擎外开的、还在进行的事件
func (e *engine) openForOneCause(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, since time.Time) []onecause.Incident {
	graph := e.corr.GetGraph(clusterID)
	var out []onecause.Incident
	add := func(id, subjectKey, sev string, started time.Time, host string) {
		happened := e.incidentStore.Happened(ctx, id).Latest
		_, typ, _ := aiops.SplitEntityKey(subjectKey)
		group, rule := e.coGroups.Member(id)
		inc := onecause.Incident{ID: id, Subject: subjectKey, Object: objectBehind(graph, subjects, subjectKey), StartedAt: started, Root: e.links.rootOf(id), Group: group,
			Blamed: e.blames.keyOf(id), Unreachable: host != "", Host: host, Node: typ == "node", Logs: subjectKey == correlator.LogsGlobalKey, Slight: !severity.AtLeast(sev, severity.Medium), Planned: e.expected.has(id),
			Trouble: aiops.TroubleOf(happened), Down: happened.Down(), Vague: !started.Before(since) && started.Before(since.Add(firstLook))}
		if group != "" {
			inc.Kind = cogroup.KindOf(rule)
		}
		out = append(out, inc)
	}
	for _, en := range e.sm.ActiveIncidents(clusterID) {
		started := en.EpisodeStartedAt
		if started == 0 && len(en.OccurrenceTimes) > 0 {
			started = en.OccurrenceTimes[len(en.OccurrenceTimes)-1]
		}
		add(en.IncidentID, en.SubjectKey, en.Severity, time.Unix(started, 0), "")
	}
	for _, inc := range e.external.list(clusterID) {
		if inc.detector == nil || model.DetectorKey(inc.detector.Key) != model.DetectorProbeUnreachable {
			continue // 证书快到期、告警条件：不是坏起来的那一刻
		}
		add(inc.incidentID, inc.subjectKey, severity.Critical, inc.startedAt, inc.detector.Target)
	}
	return out
}

// objectBehind 主体说的是哪个对象：服务取它选中的 Pod 所属的那一个工作负载，入口再往下走一步；认不出、分属几个的就是主体自己
func objectBehind(graph *aiops.DependencyGraph, subjects map[string]string, key string) string {
	if graph == nil {
		return key
	}
	next := func(from, edgeType string) (found string) {
		for _, edge := range graph.Edges {
			if edge.From != from || edge.Type != edgeType {
				continue
			}
			to := edge.To
			if owner, ok := subjects[to]; ok {
				to = owner
			}
			if found != "" && found != to {
				return ""
			}
			found = to
		}
		return found
	}
	object := key
	if _, typ, _ := aiops.SplitEntityKey(object); typ == "ingress" {
		if service := next(object, "routes_to"); service != "" {
			object = service
		}
	}
	if _, typ, _ := aiops.SplitEntityKey(object); typ == "service" {
		if owner := next(object, "selects"); owner != "" {
			return owner
		}
	}
	return object
}

// aroundOneCause 要问别处的几项：入口经过的组件只在有入口打不开时读，刚发布过没有、平时常不常坏凑够数了才问
func (e *engine) aroundOneCause(ctx context.Context, clusterID string, open []onecause.Incident) onecause.Around {
	var components []aiops.EntryWorkload
	entries := 0
	for _, inc := range open {
		if inc.Unreachable {
			entries++
		}
	}
	if entries >= onecause.MinEntries && e.entries.src != nil {
		var err error
		if components, err = e.entries.src.EntryWorkloads(ctx, clusterID); err != nil {
			log.Warn("读从外面进来经过的组件失败，这一轮不按它合", "cluster", clusterID, "err", err)
		}
	}
	return onecause.Around{
		Through: func(object, host string) bool {
			return slices.ContainsFunc(components, func(w aiops.EntryWorkload) bool { return w.Key == object && w.Covers(host) })
		},
		ReleasedAt: func(inc onecause.Incident) time.Time { return e.askOneCause(ctx, clusterID, inc).releasedAt },
		Often:      func(inc onecause.Incident) bool { return e.askOneCause(ctx, clusterID, inc).often },
		NodeMoved:  func(from, to time.Time) bool { return e.oneCause.nodeMoved(clusterID, from, to) },
	}
}

// askOneCause 查库：坏起之前不久自己发布过没有、七天里坏过几次。读不到的按没有算（只留日志）
func (e *engine) askOneCause(ctx context.Context, clusterID string, inc onecause.Incident) oneCauseAnswer {
	now := e.clockNow()
	e.oneCause.mu.Lock()
	had, ok := e.oneCause.answers[inc.ID]
	e.oneCause.mu.Unlock()
	if ok {
		return had
	}
	ctx, cancel := context.WithTimeout(ctx, releaseLookupTimeout)
	defer cancel()
	out := oneCauseAnswer{at: now}
	if _, typ, _ := aiops.SplitEntityKey(inc.Object); e.releases != nil && releaseSubjectTypes[typ] {
		at, released, err := e.releases.LastRolloutAt(ctx, clusterID, inc.Object, inc.StartedAt.Add(-time.Duration(model.ReleaseLeadSeconds)*time.Second),
			inc.StartedAt.Add(time.Duration(model.ReleaseLagSeconds)*time.Second))
		if err != nil {
			log.Warn("读工作负载的发布失败，当作没发布过", "incident", inc.ID, "object", inc.Object, "err", err)
		} else if released {
			out.releasedAt = at
		}
	}
	times, lately, err := e.incidentStore.TroubledTimes(ctx, clusterID, inc.Subject, now.Add(-oftenWithin), now.Add(-latelyWithin))
	if err != nil {
		log.Warn("读这个对象以前坏过几次失败，当作不常坏", "incident", inc.ID, "subject", inc.Subject, "err", err)
	}
	out.often = times > oftenTimes || lately > latelyTimes
	e.oneCause.mu.Lock()
	e.oneCause.answers[inc.ID] = out
	e.oneCause.mu.Unlock()
	return out
}
