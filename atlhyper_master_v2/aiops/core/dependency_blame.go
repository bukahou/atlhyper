package core

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/blame"
	"AtlHyper/atlhyper_master_v2/aiops/onecause"
	"AtlHyper/atlhyper_master_v2/clockdiff"
	"AtlHyper/model_v3/cluster"
)

// dependency_blame.go 开着的事件多出来的时间、失败，是不是都花在同一个数据库、集群外面的地址上（aiops/blame）。
// 看出来的记在事件上：列表、详情、故障链、通知、调查的材料都写它；几起说的是同一处的合成一件（one_cause.go）

const (
	// blameAfter 坏起这么久才看：太早数还没到齐；blameWithin 坏了这么久还没看出来的不再看
	blameAfter  = 2 * time.Minute
	blameWithin = 2 * time.Hour
)

// dependencyBlames 各服务调数据库、外部地址的数，与各起事件已经看出来的那一处
type dependencyBlames struct {
	tracker *blame.Tracker
	mu      sync.Mutex
	of      map[string]*aiops.DependencyBlame // 事件号 → 哪一处
}

func newDependencyBlames() dependencyBlames {
	return dependencyBlames{tracker: blame.NewTracker(), of: map[string]*aiops.DependencyBlame{}}
}

// blamedOf 这一起已经看出来的那一处；没有为 nil
func (b *dependencyBlames) blamedOf(incidentID string) *aiops.DependencyBlame {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.of[incidentID]
}

// sharedOf 这几起里说的是 key 那一处的，把它写成共同的源头（有一起写了地址的用它）；没有为 nil
func (b *dependencyBlames) sharedOf(key string, open []onecause.Incident) (shared *aiops.SharedObject) {
	for _, inc := range open {
		if d := b.blamedOf(inc.ID); key != "" && d != nil && d.Key() == key && (shared == nil || shared.Address == "") {
			shared = d.Shared()
		}
	}
	return shared
}

// note 记下（启动时从库里读回、或刚看出来）；nil = 事件关闭，不再记着
func (b *dependencyBlames) note(incidentID string, d *aiops.DependencyBlame) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.of == nil {
		b.of = map[string]*aiops.DependencyBlame{}
	}
	if d == nil {
		delete(b.of, incidentID)
		return
	}
	b.of[incidentID] = d
}

// updateBlames 这一轮开着的、没有挂在别人下面的，看是不是哪一处带的。看出来之后不收回，只跟着更新有几个调用方
func (e *engine) updateBlames(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, now time.Time) {
	if e.blames.tracker == nil || e.sm == nil || e.incidentStore == nil {
		return
	}
	e.blames.tracker.Observe(clusterID, snap.OTel)
	graph, shift := e.corr.GetGraph(clusterID), clockdiff.Shift(snap.FetchedAt, now)
	if graph == nil {
		return
	}
	for _, en := range e.sm.ActiveIncidents(clusterID) {
		started := time.Unix(en.EpisodeStartedAt, 0)
		_, typ, _ := aiops.SplitEntityKey(en.SubjectKey)
		if typ != "service" && !releaseSubjectTypes[typ] || en.Expected || now.Sub(started) < blameAfter || now.Sub(started) > blameWithin || e.links.rootOf(en.IncidentID) != "" {
			continue
		}
		var services []string
		if typ == "service" {
			services = []string{en.SubjectKey}
		} else {
			for _, edge := range graph.Edges {
				if edge.Type == "selects" && subjects[edge.To] == en.SubjectKey {
					services = append(services, edge.From)
				}
			}
		}
		found := e.blames.tracker.Of(clusterID, services, started.Add(-shift), now.Add(-shift), typ != "service")
		had := e.blames.blamedOf(en.IncidentID)
		if found == nil || had != nil && (had.Key() != found.Key() || had.Callers == found.Callers && had.Worse >= found.Worse) {
			continue
		}
		found.Since = started.UTC()
		e.blames.note(en.IncidentID, found)
		if had == nil {
			log.Info("事件多出来的时间或失败都花在同一处", "cluster", clusterID, "incident", en.IncidentID, "subject", en.SubjectKey, "kind", found.Kind, "name", found.Shared().Title(), "failing", found.Failing,
				"callers", found.Callers, "worse", found.Worse)
		}
		raw, err := found.Stored()
		if err != nil {
			continue
		}
		e.incidentStore.ApplyBlamed(ctx, en.IncidentID, raw)
	}
}
