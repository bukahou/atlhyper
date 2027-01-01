package core

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/blame"
	"AtlHyper/atlhyper_master/detect/aiops/onecause"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// dependency_blame.go 开着的事件多出来的时间、失败，是不是都花在同一个数据库、集群外面的地址上（detect/aiops/blame）。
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
	also    map[string]string                 // 挂在别人下面、自己也在调同一处的：事件号 → 哪一处（aiops.DependencyBlame.Key）
}

func newDependencyBlames() dependencyBlames {
	return dependencyBlames{tracker: blame.NewTracker(), of: map[string]*aiops.DependencyBlame{}, also: map[string]string{}}
}

// keyOf 这一起说的是哪一处（自己看出来的，或挂在别人下面、自己也在调那一处的）；没有为空串
func (b *dependencyBlames) keyOf(incidentID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := b.of[incidentID]; d != nil {
		return d.Key()
	}
	return b.also[incidentID]
}

// noteAlso 记下挂在别人下面的这一起自己也在调 key 那一处
func (b *dependencyBlames) noteAlso(incidentID, key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.also == nil {
		b.also = map[string]string{}
	}
	b.also[incidentID] = key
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
		delete(b.also, incidentID)
		return
	}
	b.of[incidentID] = d
}

// updateBlames 这一轮开着的、没有挂在别人下面的，看是不是哪一处带的。看出来之后不收回，只跟着更新有几个调用方。
// 挂在别人下面、源头已经看出是哪一处带的，也看它自己是不是也在调那一处：是的话它也是被那一处直接弄坏的，不只是跟着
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
		if typ != "service" && !releaseSubjectTypes[typ] || en.Expected || now.Sub(started) < blameAfter || now.Sub(started) > blameWithin {
			continue
		}
		above := ""
		if root := e.links.rootOf(en.IncidentID); root != "" {
			if above = e.blames.keyOf(root); above == "" || e.blames.keyOf(en.IncidentID) != "" {
				continue
			}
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
		if above != "" {
			if found != nil && found.Key() == above {
				e.blames.noteAlso(en.IncidentID, above)
			}
			continue
		}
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
