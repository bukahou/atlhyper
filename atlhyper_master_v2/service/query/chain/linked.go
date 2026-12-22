package chain

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// WithLinked 拓扑归并带出来的行（须在其余各步之后、MarkEmpty 之前调用）：
//   - 组员页（归到了源头下）：最上面一行是源头那一起的根因实体（linked_root），本事件原本的「源头」一环改叫这一起的起点（local_root）
//   - 源头页：本事件的行之后，受影响的事件一起一行（取它的根因实体，按开始先后）、被连带的对象一个一行（按首次先后），
//     各最多 model.ChainLinkedMaxLanes 行，其余合成一行「另有 N 起 / 个」
//
// 被连带的服务行画它调那个对象失败的比例（调用一侧的按格统计，与依赖行同一条查询）、入口行画入口错误率；
// hist 为 nil 时（取一环证据时）只排行、不取曲线。没有关联、也没有被连带对象的事件，链与原来一样
func WithLinked(ctx context.Context, c *model.IncidentChain, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, hist HistoryReader, snap *cluster.ClusterSnapshot, now time.Time) {
	if len(c.Timestamps) == 0 || (detail.Root == nil && len(detail.Impacted) == 0 && len(detail.Impacts) == 0) {
		return
	}
	times, step, index := axisOf(c)
	rootAt, hasRoot := rootOnset(signals, detail.RootCause)
	taken := map[string]bool{}
	for _, l := range c.Lanes {
		taken[l.Key] = true
	}
	n := len(times)

	var top []model.ChainLane
	if r := detail.Root; r != nil && r.RootCause != "" {
		lane, ok := incidentLane(*r, model.ChainRoleLinkedRoot, snap, n, index, taken)
		if ok {
			top = append(top, lane)
			for i := range c.Lanes { // 源头在最上面：本事件自己最早的一环不再叫「源头」（比它晚多久照旧按它算）
				if c.Lanes[i].Role == model.ChainRoleRoot {
					c.Lanes[i].Role = model.ChainRoleLocalRoot
				}
			}
		}
	}

	var below []model.ChainLane
	impacted := append([]aiops.IncidentLinkRef(nil), detail.Impacted...)
	sort.SliceStable(impacted, func(i, j int) bool {
		ai, aj := linkedMoment(impacted[i]), linkedMoment(impacted[j])
		if !ai.Equal(aj) {
			return ai.Before(aj)
		}
		return impacted[i].IncidentID < impacted[j].IncidentID
	})
	var rest int
	for i, ref := range impacted {
		if len(below) == model.ChainLinkedMaxLanes {
			rest = len(impacted) - i
			break
		}
		if lane, ok := incidentLane(ref, model.ChainRoleImpacted, snap, n, index, taken); ok {
			// 与源头比同一种时刻：两边的信号开始变坏；那一起没存下信号时改用两起各自的开立时刻（不画起点，见 incidentLane）
			switch {
			case !ref.Onset.IsZero():
				if lane.DelayFromRootSeconds = delaySince(ref.Onset, rootAt, hasRoot); lane.DelayFromRootSeconds != nil {
					lane.Linked.ComparedBy = model.ChainComparedByOnset
				}
			case !ref.StartedAt.IsZero() && !detail.StartedAt.IsZero():
				lane.DelayFromRootSeconds = delaySince(ref.StartedAt, detail.StartedAt, true)
				lane.Linked.ComparedBy = model.ChainComparedByOpening
			}
			below = append(below, lane)
		}
	}
	if rest > 0 {
		below = append(below, moreLane("lane-impacted-more", model.ChainRoleImpactedMore, rest, n))
	}

	rest = 0
	var affected []model.ChainLane
	for i, a := range detail.Impacts {
		if len(affected) == model.ChainLinkedMaxLanes {
			rest = len(detail.Impacts) - i
			break
		}
		if lane, ok := affectedLane(a, snap, n, index, taken); ok {
			lane.DelayFromRootSeconds = delaySince(a.FirstSeen, rootAt, hasRoot)
			affected = append(affected, lane)
		}
	}
	if hist != nil && len(affected) > 0 {
		fillAffectedSeries(ctx, affected, detail.ClusterID, hist, snap, times, step, index, now)
	}
	below = append(below, affected...)
	if rest > 0 {
		below = append(below, moreLane("lane-affected-more", model.ChainRoleAffectedMore, rest, n))
	}

	if len(top) == 0 && len(below) == 0 {
		return
	}
	lanes := make([]model.ChainLane, 0, len(top)+len(c.Lanes)+len(below))
	lanes = append(append(append(lanes, top...), c.Lanes...), below...)
	c.Lanes = lanes
}

// incidentLane 另一起事件（源头或受影响的）的一行：它的根因实体；那一行已在链上时不再加
func incidentLane(ref aiops.IncidentLinkRef, role string, snap *cluster.ClusterSnapshot, n int, index func(time.Time) *int, taken map[string]bool) (model.ChainLane, bool) {
	ns, typ, name := aiops.SplitEntityKey(ref.RootCause)
	key := "lane-" + ref.RootCause
	if ref.RootCause == "" || taken[key] {
		return model.ChainLane{}, false
	}
	taken[key] = true
	started := utc(linkedMoment(ref))
	var onset *int
	if !ref.Onset.IsZero() {
		onset = index(ref.Onset)
	}
	lane := model.ChainLane{
		Key: key, Type: typ,
		Entity: model.ChainEntity{Key: ref.RootCause, Kind: typ, Namespace: ns, Name: name, Environment: envOfKey(ref.RootCause),
			Present: presentIn(snap, aiops.IncidentMember{EntityType: typ, Namespace: ns, Name: name})},
		Values: make([]*float64, n), Role: role, Marks: []model.ChainMark{}, Status: "ok", Note: model.ChainNoteLinked,
		OnsetIndex: onset,
		Linked:     &model.ChainLinked{IncidentID: ref.IncidentID, State: string(ref.State), Severity: ref.Severity, StartedAt: &started},
	}
	return lane, true
}

// linkedMoment 另一起事件那一行的「开始」：它的根因实体的信号开始变坏的时刻（与源头一环同一种时刻）；取不到信号时为那一起的开立时刻
func linkedMoment(ref aiops.IncidentLinkRef) time.Time {
	if !ref.Onset.IsZero() {
		return ref.Onset
	}
	return ref.StartedAt
}

// SignalsReader 读一起事件的成员信号（查询层传事件引擎的读法）
type SignalsReader func(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error)

// WithLinkedOnsets 给源头与受影响的那几起补上 Onset（它们各自根因实体的信号开始变坏的时刻），
// 故障链上这几行与本事件各环比的就是同一种时刻。返回补过的副本，不改传入的 detail；读不到的那一起留零值
func WithLinkedOnsets(ctx context.Context, detail *aiops.IncidentDetail, read SignalsReader) *aiops.IncidentDetail {
	if read == nil || (detail.Root == nil && len(detail.Impacted) == 0) {
		return detail
	}
	cp := *detail
	onsetOf := func(ref aiops.IncidentLinkRef) time.Time {
		signals, err := read(ctx, ref.IncidentID)
		if err != nil {
			return time.Time{}
		}
		at, _ := rootOnset(signals, ref.RootCause)
		return at
	}
	if detail.Root != nil {
		root := *detail.Root
		root.Onset = onsetOf(root)
		cp.Root = &root
	}
	cp.Impacted = make([]aiops.IncidentLinkRef, len(detail.Impacted))
	for i, ref := range detail.Impacted {
		ref.Onset = onsetOf(ref)
		cp.Impacted[i] = ref
	}
	return &cp
}

// affectedLane 一个被连带的对象的一行（服务 / 入口 / 域名）；那一行已在链上时不再加
func affectedLane(a aiops.IncidentAffected, snap *cluster.ClusterSnapshot, n int, index func(time.Time) *int, taken map[string]bool) (model.ChainLane, bool) {
	key := "lane-" + a.EntityKey
	if taken[key] {
		return model.ChainLane{}, false
	}
	taken[key] = true
	ns, _, name := aiops.SplitEntityKey(a.EntityKey)
	entity := model.ChainEntity{Key: a.EntityKey, Kind: a.Kind, Namespace: ns, Name: name, Environment: envOfKey(a.EntityKey), Present: true}
	switch a.Kind {
	case "service":
		entity.Present = presentIn(snap, aiops.IncidentMember{EntityType: "service", Namespace: ns, Name: name})
	case "external":
		entity.Host = name
	case "ingress":
		if snap != nil {
			if hosts := snap.HostsOf(slo.ServiceKey(ns, name)); len(hosts) > 0 {
				entity.Host = hosts[0]
			}
		}
	}
	first := utc(a.FirstSeen)
	failed := a.FailedCalls
	return model.ChainLane{
		Key: key, Type: a.Kind, Entity: entity, Values: make([]*float64, n), Role: model.ChainRoleAffected, Marks: []model.ChainMark{},
		Status: "ok", Note: model.ChainNoteLinked, OnsetIndex: index(a.FirstSeen),
		Linked: &model.ChainLinked{StartedAt: &first, Via: a.Via, ViaName: a.ViaName, ViaEnvironment: a.ViaEnvironment, Edge: a.Edge, Source: a.Source, FailedCalls: &failed, PeakErrorPct: a.PeakErrorPct},
	}, true
}

// moreLane 超出上限的合成一行
func moreLane(key, role string, more, n int) model.ChainLane {
	return model.ChainLane{
		Key: key, Type: model.ChainLaneTypeMore, Entity: model.ChainEntity{Present: true}, Values: make([]*float64, n), Role: role,
		Marks: []model.ChainMark{}, Status: "ok", Note: model.ChainNoteLinked, Linked: &model.ChainLinked{More: more},
	}
}

// fillAffectedSeries 被连带的服务行与入口行的曲线：服务按命名空间各问一次调用边的按格统计（调用一侧，与依赖行同一条查询），
// 画它调 Via 那个服务失败的比例；入口问一次入口的按格统计，画错误率。域名行不画（探测见外部一行）
func fillAffectedSeries(ctx context.Context, lanes []model.ChainLane, clusterID string, hist HistoryReader, snap *cluster.ClusterSnapshot, times []time.Time, step time.Duration, index func(time.Time) *int, now time.Time) {
	from, to := times[0], times[len(times)-1].Add(step)
	namespaces := map[string]bool{}
	needIngress := false
	for _, l := range lanes {
		switch l.Type {
		case "service":
			namespaces[l.Entity.Namespace] = true
		case "ingress":
			needIngress = true
		}
	}
	if len(namespaces) == 0 && !needIngress {
		return
	}
	if reason := historyLimit(to, len(times), now); reason != "" {
		for i := range lanes {
			if lanes[i].Type == "service" || lanes[i].Type == "ingress" {
				lanes[i].Status, lanes[i].Reason = "unavailable", reason
			}
		}
		return
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	edges := map[string][]apm.EdgeTimeSeries{}
	edgeErr := map[string]error{}
	for ns := range namespaces {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := hist.EdgeSeries(ctx, clusterID, ns, from, to, step)
			mu.Lock()
			defer mu.Unlock()
			edges[ns], edgeErr[ns] = callgraph.Series(snap, s), err
		}()
	}
	var ingress []slo.SLOHistoryPoint
	var ingressErr error
	if needIngress {
		wg.Add(1)
		go func() { defer wg.Done(); ingress, ingressErr = hist.IngressSeries(ctx, clusterID, from, to, step) }()
	}
	wg.Wait()

	fill := func(l *model.ChainLane, metric *model.ChainMetric, points []point, err error) {
		switch {
		case err != nil:
			l.Status, l.Reason = "unavailable", reasonOf(err)
		case len(points) == 0:
			l.Status, l.Reason = "unavailable", model.ChainReasonNoSeries
		default:
			l.Metric = metric
			for _, p := range points {
				if k := index(p.at); k != nil {
					v := p.v
					if old := l.Values[*k]; old == nil || v > *old {
						l.Values[*k] = &v
					}
				}
			}
		}
		l.Current = currentOf(l, times)
	}
	for i := range lanes {
		l := &lanes[i]
		switch l.Type {
		case "service":
			source := l.Entity.Namespace + "/" + l.Entity.Name
			target := serviceTarget(l.Linked.Via)
			var pts []point
			for _, e := range edges[l.Entity.Namespace] {
				if e.Source != source || e.Target != target {
					continue
				}
				for _, p := range e.Points {
					if p.Calls > 0 {
						pts = append(pts, point{p.At, float64(p.Errors) * 100 / float64(p.Calls)})
					}
				}
			}
			fill(l, &model.ChainMetric{Key: model.ChainMetricCallErrorRate, Unit: "percent"}, pts, edgeErr[l.Entity.Namespace])
		case "ingress":
			key := slo.ServiceKey(l.Entity.Namespace, l.Entity.Name)
			var pts []point
			for _, p := range ingress {
				if p.ServiceKey == key {
					pts = append(pts, point{p.Timestamp, p.ErrorRate})
				}
			}
			fill(l, &model.ChainMetric{Key: model.ChainMetricIngressErrorRate, Unit: "percent"}, pts, ingressErr)
		}
	}
}

// serviceTarget 服务的实体键 → 调用边上被调方的写法（命名空间/服务名）；不是服务时原样
func serviceTarget(entityKey string) string {
	ns, typ, name := aiops.SplitEntityKey(entityKey)
	if typ != "service" {
		return entityKey
	}
	return strings.Join([]string{ns, name}, "/")
}
