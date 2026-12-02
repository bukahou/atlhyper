// Package chain 故障链的组装（查询层，只读）：把一起事件的成员排成一环一行，配上各自的序列、起点与角色。
//
// 服务 P95 与节点内存取快照里最近 1 小时、每分钟一点的预聚合；Pod 的内存经 Agent 按链的时间轴取（kubelet 统计）；
// 入口的序列要先把域名对上 SLO 的服务键，先标 unavailable，照样占一行。
package chain

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

const step = time.Minute

// 时间轴：事件开始前 8 分钟起；进行中的到现在，其余到异常结束（开始 + 持续）后 5 分钟。
// 不用 ResolvedAt：它是观察期满关闭的时刻，比异常结束晚得多
const (
	lead  = 8 * time.Minute
	trail = 5 * time.Minute
)

var typeRank = map[string]int{"ingress": 0, "service": 1, "pod": 2, "node": 3}

// 记成标记的 K8s 事件原因
var markKinds = map[string]string{"OOMKilling": "oom_killed", "Killing": "killed", "BackOff": "backoff", "Unhealthy": "unhealthy"}

// Build 组装一起事件的故障链；snap 为 nil 时服务与节点没有曲线，pods 为 nil 时 Pod 没有曲线
func Build(ctx context.Context, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, snap *cluster.ClusterSnapshot, pods PodSeriesReader, now time.Time) *model.IncidentChain {
	from := detail.StartedAt.Add(-lead).Truncate(step)
	to := now
	if detail.State != aiops.StateWarning && detail.State != aiops.StateIncident {
		if end := detail.StartedAt.Add(time.Duration(detail.DurationS)*time.Second + trail); end.Before(now) {
			to = end
		}
	}
	to = to.Truncate(step)
	if !to.After(from) {
		to = from.Add(step)
	}
	n := int(to.Sub(from)/step) + 1
	times := make([]time.Time, n)
	out := &model.IncidentChain{IncidentID: detail.ID, Window: model.ChainWindow{From: utc(from), To: utc(to), StepSeconds: int(step.Seconds())}, Timestamps: make([]string, n), Lanes: []model.ChainLane{}}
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
	for _, s := range signals {
		if t, ok := onset[s.EntityKey]; !ok || s.FirstSeen.Before(t) {
			onset[s.EntityKey] = s.FirstSeen
		}
	}
	series := seriesSource(snap)
	oldest := series.oldest()
	podLanes := fetchPodLanes(ctx, pods, detail.ClusterID, detail.Members, from, to)
	podsTooLong := pods != nil && podLanes == nil

	for _, m := range detail.Members {
		if _, ok := typeRank[m.EntityType]; !ok {
			continue // logs 等不是一个组件的成员不画
		}
		lane := model.ChainLane{
			Key:    "lane-" + m.EntityKey,
			Type:   m.EntityType,
			Entity: model.ChainEntity{Key: m.EntityKey, Kind: m.EntityType, Namespace: m.Namespace, Name: m.Name},
			Values: make([]*float64, n),
			Role:   model.ChainRoleContext,
			Marks:  []model.ChainMark{},
			Status: "ok",
		}
		if t, ok := onset[m.EntityKey]; ok {
			lane.OnsetIndex = index(t)
			lane.Role = model.ChainRolePropagated
		}
		if m.EntityKey == detail.RootCause {
			lane.Role = model.ChainRoleRoot
		}
		metric, points := series.forMember(m)
		switch {
		case m.EntityType == "pod" && podsTooLong:
			lane.Status, lane.Reason = "unavailable", model.ChainReasonOutOfWindow
		case m.EntityType == "pod":
			got, fetched := podLanes[m.EntityKey]
			fillPodLane(&lane, got, fetched, index)
		case metric == nil:
			lane.Status, lane.Reason = "unavailable", model.ChainReasonNoSeries
		case oldest.IsZero() || to.Before(oldest):
			lane.Status, lane.Reason = "unavailable", model.ChainReasonOutOfWindow
		default:
			lane.Metric = metric
			for _, p := range points {
				if i := index(p.at); i != nil {
					v := p.v
					lane.Values[*i] = &v
				}
			}
		}
		if m.EntityType == "pod" && snap != nil {
			lane.Marks = podMarks(snap.Events, m.Namespace, m.Name, index)
		}
		out.Lanes = append(out.Lanes, lane)
	}

	withDelays(out, onset, detail.RootCause)
	sort.SliceStable(out.Lanes, func(i, j int) bool {
		a, b := out.Lanes[i], out.Lanes[j]
		if typeRank[a.Type] != typeRank[b.Type] {
			return typeRank[a.Type] < typeRank[b.Type]
		}
		return a.Entity.Name < b.Entity.Name
	})
	return out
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
			marks = append(marks, model.ChainMark{Index: *i, Kind: kind})
		}
	}
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].Index < marks[j].Index })
	return marks
}

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }
