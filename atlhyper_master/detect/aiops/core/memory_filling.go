package core

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/memoryfill"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// memory_filling.go 「内存快到上限」（detect/aiops/memoryfill）在引擎里的一环：每份快照给它各容器的内存，快到上限的接到工作负载上，
// 不经风险评分（离出事还有几个小时，不该让别人跟着开）。真的到了上限被终止时，容器异常落在同一个工作负载上，还是同一起

// memoryFillingRisk 开在「中」：还没出事
const memoryFillingRisk = 0.55

// killedJustNow 容器被终止到这一刻不超过这么久，算这一次的原因
const killedJustNow = 5 * time.Minute

// memoryTrends 各容器的内存走势与它落库的地方
type memoryTrends struct {
	tracker *memoryfill.Tracker
	repo    database.MemoryTrendRepository
}

func (m memoryTrends) load(ctx context.Context) {
	if m.repo == nil {
		return
	}
	saved, err := m.repo.LoadAll(ctx)
	if err != nil {
		log.Warn("读内存走势失败，各容器的内存从头看起", "err", err)
	}
	for clusterID, data := range saved {
		if err := m.tracker.Restore(clusterID, data); err != nil {
			log.Warn("内存走势读不回来，这个集群从头看起", "cluster", clusterID, "err", err)
		}
	}
}

// save 到点的（all = 全部）写进库
func (m memoryTrends) save(ctx context.Context, now time.Time, all bool) {
	if m.repo == nil || m.tracker == nil {
		return
	}
	due, err := m.tracker.Snapshot(now, all)
	if err != nil {
		log.Error("内存走势落库失败", "err", err)
	}
	for clusterID, data := range due {
		if err := m.repo.Save(ctx, clusterID, data, now); err != nil {
			log.Error("内存走势落库失败", "cluster", clusterID, "err", err)
		}
	}
}

// overlayMemoryFilling 把内存快到上限的接到工作负载的主体风险上。送来之前已经连着判过两次：当场开、当场告诉人
func (e *engine) overlayMemoryFilling(clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, subjectRisks map[string]*aiops.SubjectRisk, at time.Time) {
	if e.memory.tracker == nil {
		return
	}
	found := e.memory.tracker.Observe(clusterID, snap, subjects, at)
	on := e.detectorOn(model.DetectorMemoryFilling)
	for i := range found {
		f := &found[i]
		if f.Quiet || !on && e.sm.OpenIncidentOf(clusterID, f.Subject) == "" {
			continue // 一天之内说过一次的不再开；关着时只留已有进行中事件的（那一起照常走完）
		}
		raiseSubject(subjectRisks, f.Subject, raised{risk: memoryFillingRisk, confirmed: memoryFillingRisk, since: at, held: f.Held,
			signal: aiops.RiskSignal{Metric: aiops.MetricMemoryFilling, Score: memoryFillingRisk, Detail: f.Memory.Words(), Memory: &f.Memory}})
	}
}

// memoryEndOf 进入恢复观察的这一起说过「内存快到上限」：是怎么结束的；被系统终止了的照「容器出问题」说，为 nil
func (e *engine) memoryEndOf(t aiops.IncidentTransition) *aiops.MemoryEnd {
	if t.Kind != aiops.TransitionRecoveryStarted || t.SubjectGone || e.memory.tracker == nil {
		return nil
	}
	end := e.memory.tracker.EndOf(t.ClusterID, t.SubjectKey)
	if end == nil || end.Reason == aiops.MemoryKilled || end.At.Before(t.EpisodeStartedAt) {
		return nil
	}
	return end
}

// MemoryFillingNow 见 aiops.Engine
func (e *engine) MemoryFillingNow(clusterID, subjectKey string) *aiops.MemoryFilling {
	if e.memory.tracker == nil {
		return nil
	}
	return e.memory.tracker.Now(clusterID, subjectKey)
}

// MemoryNearLimit 见 aiops.Engine
func (e *engine) MemoryNearLimit(clusterID string) []aiops.MemoryNearLimit {
	if e.memory.tracker == nil {
		return nil
	}
	return e.memory.tracker.NearLimit(clusterID, e.clockNow())
}

// killedWhileFilling 说过「内存快到上限」、这一刻因为副本少了升高了严重度：刚被系统终止的那一次（「容器出问题」下一轮才认得出）；不是为 nil
func (e *engine) killedWhileFilling(t aiops.IncidentTransition, risk *aiops.SubjectRisk) *aiops.MemoryKill {
	if t.Kind != aiops.TransitionSeverityRaised || risk == nil || e.store == nil || e.memory.tracker == nil {
		return nil
	}
	filling, pods := false, map[string]bool{}
	for _, m := range risk.Members {
		pods[m.EntityKey] = m.EntityType == "pod"
		filling = filling || slices.ContainsFunc(m.Signals, func(s aiops.RiskSignal) bool { return s.Metric == aiops.MetricMemoryFilling })
	}
	// 只有这一个在涨的，被终止的那一刻就不再算在涨了：看它是不是刚这样结束的
	if end := e.memory.tracker.EndOf(t.ClusterID, t.SubjectKey); end != nil && end.Reason == aiops.MemoryKilled && t.At.Sub(end.At) < killedJustNow {
		filling = true
	}
	snap, err := e.store.GetSnapshot(t.ClusterID)
	if !filling || err != nil || snap == nil {
		return nil
	}
	if kill, killed := latestMemoryKill(snap, pods); kill != nil && t.At.Sub(kill.At) < killedJustNow {
		e.memoryKills.noteTold(t, killed)
		return kill
	}
	return nil
}
