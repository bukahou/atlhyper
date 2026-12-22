// Package chain 故障链的组装（查询层，只读）：把一起事件的成员排成一环一行，配上各自的序列、起点与角色。
//
// 入口错误率、服务 P95 与节点内存取快照里最近 1 小时、每分钟一点的预聚合（入口实体按后端服务命名，对上 SLO 的服务键）；
// 快照盖不住时间轴时，入口、服务、依赖由 WithHistory 按时间轴经 Agent 另取，节点没有历史；
// Pod 的内存经 Agent 按链的时间轴取（kubelet 统计）。
package chain

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// 步长按窗口选：3 小时以内每分钟一格（快照只有每分钟的点，更细的取不到），更长的 5 分钟一格，点数不至于上千
const (
	fineStep   = time.Minute
	coarseStep = 5 * time.Minute
	fineWindow = 3 * time.Hour
)

// 时间轴：事件开始前 8 分钟起；进行中的到现在，其余到异常结束（开始 + 持续）后 5 分钟。
// 不用 ResolvedAt：它是观察期满关闭的时刻，比异常结束晚得多
const (
	lead  = 8 * time.Minute
	trail = 5 * time.Minute
)

// 行的顺序：入口 → 服务 → 依赖（服务调用的下游）→ Pod → 节点
var typeRank = map[string]int{"external": -1, "ingress": 0, "service": 1, "dependency": 2, "pod": 3, "node": 4}

// 记成标记的 K8s 事件原因
var markKinds = map[string]string{"OOMKilling": "oom_killed", "Killing": "killed", "BackOff": "backoff", "Unhealthy": "unhealthy"}

// Build 组装一起事件的故障链；snap 为 nil 时服务与节点没有曲线，pods 为 nil 时 Pod 没有曲线
func Build(ctx context.Context, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, snap *cluster.ClusterSnapshot, pods PodSeriesReader, now time.Time) *model.IncidentChain {
	to := now
	if detail.State != aiops.StateWarning && detail.State != aiops.StateIncident {
		if end := detail.StartedAt.Add(time.Duration(detail.DurationS)*time.Second + trail); end.Before(now) {
			to = end
		}
	}
	step := fineStep
	if to.Sub(detail.StartedAt.Add(-lead)) > fineWindow {
		step = coarseStep
	}
	from := detail.StartedAt.Add(-lead).Truncate(step)
	to = to.Truncate(step)
	if !to.After(from) {
		to = from.Add(step)
	}
	n := int(to.Sub(from)/step) + 1
	times := make([]time.Time, n)
	out := &model.IncidentChain{IncidentID: detail.ID, Window: model.ChainWindow{From: utc(from), To: utc(to), StepSeconds: int(step.Seconds())}, Timestamps: make([]string, n), Lanes: []model.ChainLane{},
		Changes: []model.ChangeItem{}, OtherChanges: []model.ChangeItem{}, ChangeSummary: []model.Phrase{}, Timeline: []model.IncidentTimelineEntry{}, Brief: emptyBrief(), Round: roundOf(detail), ChangesBeforeSeconds: model.ChainChangesBeforeSeconds}
	for i := range times {
		times[i] = from.Add(time.Duration(i) * step)
		out.Timestamps[i] = utc(times[i])
	}
	index := func(t time.Time) *int {
		if t.Before(from) || t.After(to.Add(step)) {
			return nil
		}
		i := int(t.Sub(from) / step)
		if i >= n {
			i = n - 1
		}
		return &i
	}

	onset := map[string]time.Time{}
	errorSignals := map[string]bool{} // 错误率异常的成员：服务行画错误率（错误率与时延都异常时先看错误）
	for _, s := range signals {
		if t, ok := onset[s.EntityKey]; !ok || s.FirstSeen.Before(t) {
			onset[s.EntityKey] = s.FirstSeen
		}
		if aiops.IsErrorRateSignal(s.Metric) {
			errorSignals[s.EntityKey] = true
		}
	}
	series := seriesSource(snap)
	oldest := series.oldest()
	// 服务、入口、依赖一律由 WithHistory 按事件自己的时间轴另取（每格是那一格自己的值；快照里的是最近 15 分钟的滚动汇总，
	// 用它画最近的事件，过一小时再看同一起事件曲线会变样）。节点只有快照的最近 1 小时：盖不住整条时间轴时没有曲线
	covered := !oldest.IsZero() && !from.Before(oldest)
	podLanes := fetchPodLanes(ctx, pods, detail.ClusterID, detail.Members, from, to, step)
	podsTooLong := pods != nil && podLanes == nil

	for _, m := range detail.Members {
		if _, ok := typeRank[m.EntityType]; !ok {
			continue // logs 等不是一个组件的成员不画
		}
		lane := model.ChainLane{
			Key:    "lane-" + m.EntityKey,
			Type:   m.EntityType,
			Entity: model.ChainEntity{Key: m.EntityKey, Kind: m.EntityType, Namespace: m.Namespace, Name: m.Name, Environment: envOfKey(m.EntityKey), Present: presentIn(snap, m)},
			Values: make([]*float64, n),
			Role:   model.ChainRoleContext,
			Marks:  []model.ChainMark{},
			Status: "ok",
		}
		if m.EntityType == "ingress" && snap != nil {
			if hosts := snap.HostsOf(slo.ServiceKey(m.Namespace, m.Name)); len(hosts) > 0 {
				lane.Entity.Host = hosts[0]
			}
		}
		if t, ok := onset[m.EntityKey]; ok {
			lane.OnsetIndex = index(t)
			lane.Role = model.ChainRolePropagated
		}
		if m.EntityKey == detail.RootCause {
			lane.Role = model.ChainRoleRoot
		}
		lane.DrawErrorRate = m.EntityType == "service" && errorSignals[m.EntityKey]
		metric, points := series.forMember(m)
		switch {
		case m.EntityType == "pod" && podsTooLong:
			lane.Status, lane.Reason = "unavailable", model.ChainReasonTooLong
		case m.EntityType == "pod":
			got, fetched := podLanes[m.EntityKey]
			fillPodLane(&lane, got, fetched, index)
		case historyTypes[m.EntityType] || !covered:
			lane.Status, lane.Reason = "unavailable", model.ChainReasonNoHistory
		case metric == nil:
			lane.Status, lane.Reason = "unavailable", model.ChainReasonNoSeries
		default:
			lane.Metric = metric
			for _, p := range points {
				if i := index(p.at); i != nil {
					v := p.v
					if old := lane.Values[*i]; old == nil || v > *old { // 一格里有多个点时取最大值
						lane.Values[*i] = &v
					}
				}
			}
		}
		if m.EntityType == "pod" && snap != nil {
			lane.Marks = podMarks(snap.Events, m.Namespace, m.Name, index)
		}
		lane.Current = currentOf(&lane, times)
		lane.Note = noteOf(&lane)
		out.Lanes = append(out.Lanes, lane)
	}

	out.Lanes = append(out.Lanes, dependencyLanes(detail.Members, snap, n, times)...)
	withDelays(out, onset, detail.RootCause)
	sortLanes(out.Lanes)
	return out
}

// sortLanes 按类型排（入口 → 服务 → 依赖 → Pod → 节点）；同类按开始出问题的先后，没有起点的排在后面、再按名字
func sortLanes(lanes []model.ChainLane) {
	sort.SliceStable(lanes, func(i, j int) bool {
		a, b := lanes[i], lanes[j]
		if typeRank[a.Type] != typeRank[b.Type] {
			return typeRank[a.Type] < typeRank[b.Type]
		}
		if (a.OnsetIndex == nil) != (b.OnsetIndex == nil) {
			return a.OnsetIndex != nil
		}
		if a.OnsetIndex != nil && *a.OnsetIndex != *b.OnsetIndex {
			return *a.OnsetIndex < *b.OnsetIndex
		}
		return a.Entity.Name < b.Entity.Name
	})
}

// currentOf 这一环最后一个有值的点（每行右侧的「现在的值」）；没有曲线时为 nil
func currentOf(lane *model.ChainLane, times []time.Time) *model.ChainCurrent {
	if lane.Metric == nil {
		return nil
	}
	for i := len(lane.Values) - 1; i >= 0; i-- {
		if v := lane.Values[i]; v != nil {
			return &model.ChainCurrent{Value: *v, Unit: lane.Metric.Unit, At: utc(times[i])}
		}
	}
	return nil
}

// noteOf 每行右侧那句话的代码：被终止过 → killed；有起点 → onset；取不到曲线 → unavailable；其余 → no_signal
func noteOf(lane *model.ChainLane) string {
	for _, m := range lane.Marks {
		if m.Kind == "oom_killed" || m.Kind == "killed" {
			return model.ChainNoteKilled
		}
	}
	switch {
	case lane.OnsetIndex != nil:
		return model.ChainNoteOnset
	case lane.Status == "unavailable":
		return model.ChainNoteUnavailable
	}
	return model.ChainNoteNoSignal
}

// withDelays 每一环比源头晚多久，以及整条链的传播时长（最早起点到最晚起点）
func withDelays(out *model.IncidentChain, onset map[string]time.Time, root string) {
	var first, last time.Time
	count := 0
	for _, t := range onset {
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if t.After(last) {
			last = t
		}
		count++
	}
	if count >= 2 {
		s := int(last.Sub(first).Seconds())
		out.PropagationSeconds = &s
	}
	rootAt, ok := onset[root]
	if !ok {
		return
	}
	for i := range out.Lanes {
		if t, has := onset[out.Lanes[i].Entity.Key]; has {
			d := int(t.Sub(rootAt).Seconds())
			out.Lanes[i].DelayFromRootSeconds = &d
		}
	}
}

// rootOnset 源头开始出问题的时刻：根因实体最早的信号；没有时 ok 为假（Build 的 withDelays 与后加的外部、运行时行同一个起点）
func rootOnset(signals []aiops.MemberSignal, root string) (at time.Time, ok bool) {
	for _, s := range signals {
		if s.EntityKey == root && (!ok || s.FirstSeen.Before(at)) {
			at, ok = s.FirstSeen, true
		}
	}
	return at, ok
}

// delaySince 起点 t 比源头晚多少秒（早为负）；没有源头起点时为 nil
func delaySince(t time.Time, rootAt time.Time, ok bool) *int {
	if !ok {
		return nil
	}
	d := int(t.Sub(rootAt).Seconds())
	return &d
}

func podMarks(events []cluster.Event, ns, name string, index func(time.Time) *int) []model.ChainMark {
	marks := []model.ChainMark{}
	for _, e := range events {
		if e.InvolvedObject.Kind != "Pod" || e.InvolvedObject.Namespace != ns || e.InvolvedObject.Name != name {
			continue
		}
		kind, ok := markKinds[e.Reason]
		if !ok {
			continue
		}
		if i := index(e.LastTimestamp); i != nil {
			marks = append(marks, model.ChainMark{Index: *i, Kind: kind, Count: max(int(e.Count), 1)})
		}
	}
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].Index < marks[j].Index })
	return marks
}

// envOfKey 实体键里带的环境（服务实体；其余为空串），显示用
func envOfKey(key string) string {
	_, env := aiops.EntityLabel(key)
	return env
}

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// presentIn 成员的对象现在还在不在集群里：Pod、节点、K8s Service 按快照判；没有快照、或不是这几类时为 true
func presentIn(snap *cluster.ClusterSnapshot, m aiops.IncidentMember) bool {
	if snap == nil {
		return true
	}
	switch m.EntityType {
	case "pod":
		return findPod(snap, m.Namespace, m.Name) != nil
	case "node":
		return findNode(snap, m.Name) != nil
	case "service":
		for i := range snap.Services {
			if s := &snap.Services[i].Summary; s.Namespace == m.Namespace && s.Name == m.Name {
				return true
			}
		}
		return false
	}
	return true
}

// MarkEmpty 各环都排完（含外部、运行时）后链仍为空、而事件有成员：成员都是画不成曲线的种类（Job、定时任务等），
// 标出原因，页面改指下面的关键证据（失败原因、各容器怎么结束的都在那里）
func MarkEmpty(c *model.IncidentChain, detail *aiops.IncidentDetail) {
	own := 0
	for _, l := range c.Lanes {
		if l.Linked == nil { // 拓扑归并带出来的行不算本事件的行
			own++
		}
	}
	if own == 0 && len(detail.Members) > 0 {
		c.EmptyReason = model.ChainEmptyNoDrawableMembers
	}
}
