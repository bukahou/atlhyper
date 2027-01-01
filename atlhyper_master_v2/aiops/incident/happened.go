package incident

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// happenedMemory 还没关闭的事件记着的「出了什么事」：每分钟比一次，有变化才写库
type happenedMemory struct {
	mu      sync.Mutex
	records map[string]aiops.HappenedRecord
}

// RecordHappened 又坏了、更坏了：记下这一次说的是什么事；别的变化（关闭）只是不再记着它
func (s *Store) RecordHappened(ctx context.Context, t aiops.IncidentTransition) {
	switch t.Kind {
	case aiops.TransitionClosed, aiops.TransitionClosedStale, aiops.TransitionNewUsual:
		s.happened.mu.Lock()
		delete(s.happened.records, t.IncidentID)
		s.happened.mu.Unlock()
		return
	case aiops.TransitionCreated, aiops.TransitionRecurred, aiops.TransitionSeverityRaised, aiops.TransitionEscalated, aiops.TransitionExpectedOverdue:
	default:
		return
	}
	if h := aiops.HappenedOf(t); h != nil {
		s.keepHappened(ctx, t.IncidentID, func(r aiops.HappenedRecord) (aiops.HappenedRecord, bool) { return r.Changed(h), true })
	}
}

// RefreshHappened 还没好的事件又看了一眼：同一种问题的数变了就跟上
func (s *Store) RefreshHappened(ctx context.Context, incidentID string, risk *aiops.SubjectRisk, serving *aiops.WorkloadReplicas, at time.Time) {
	h := &aiops.Happened{At: at, Problem: ProblemOf(risk), Serving: serving}
	s.keepHappened(ctx, incidentID, func(r aiops.HappenedRecord) (aiops.HappenedRecord, bool) { return r.Seen(h) })
}

func (s *Store) keepHappened(ctx context.Context, incidentID string, next func(aiops.HappenedRecord) (aiops.HappenedRecord, bool)) {
	s.happened.mu.Lock()
	defer s.happened.mu.Unlock()
	record, changed := next(s.happenedLocked(ctx, incidentID))
	if s.happened.records == nil {
		s.happened.records = map[string]aiops.HappenedRecord{}
	}
	s.happened.records[incidentID] = record
	if !changed {
		return
	}
	stored := record.JSON()
	s.submit(ctx, pendingWrite{"记下出了什么事 " + incidentID, func(ctx context.Context) error {
		return s.repo.SetHappened(ctx, incidentID, stored)
	}})
}

// Happened 还没关闭的这一起记着的「出了什么事」；没有记着的为空的一份
func (s *Store) Happened(ctx context.Context, incidentID string) aiops.HappenedRecord {
	s.happened.mu.Lock()
	defer s.happened.mu.Unlock()
	return s.happenedLocked(ctx, incidentID)
}

// happenedLocked 记着的那一份；主控重启之后第一次，接着库里的
func (s *Store) happenedLocked(ctx context.Context, incidentID string) aiops.HappenedRecord {
	record, known := s.happened.records[incidentID]
	if known {
		return record
	}
	row, err := s.repo.GetByID(ctx, incidentID)
	switch {
	case err != nil:
		log.Warn("读事件记下的「出了什么事」失败", "id", incidentID, "err", err)
		return record
	case row != nil:
		record = aiops.ParseHappenedRecord(row.HappenedJSON)
	}
	if s.happened.records == nil {
		s.happened.records = map[string]aiops.HappenedRecord{}
	}
	s.happened.records[incidentID] = record
	return record
}

// StillOpen 库里的这一起还在进行（警告 / 事件中）
func StillOpen(row *database.AIOpsIncident) bool {
	return row.State == string(aiops.StateWarning) || row.State == string(aiops.StateIncident)
}

// StoredWhat 库里一起事件的「出了什么事」（与页面同一句）；没有存下的为 nil
func StoredWhat(state aiops.EntityState, stored string) *aiops.IncidentWhat {
	return whatOf(state, stored)
}

// whatOf 页面写的「出了什么事」：还没好的说现在，好了的说最重的那一次；没有存下的为 nil（详情按证据写）
func whatOf(state aiops.EntityState, stored string) *aiops.IncidentWhat {
	r := aiops.ParseHappenedRecord(stored)
	h := r.Worst
	if state == aiops.StateWarning || state == aiops.StateIncident {
		h = r.Latest
	}
	if h == nil {
		return nil
	}
	return aiops.WhatOf(h)
}

// fromEvidence 按证据写一句；知道是哪个网址的带上网址
func fromEvidence(headline *aiops.IncidentHeadline, evidence []aiops.IncidentEvidence, started time.Time, detector *aiops.IncidentDetector) *aiops.IncidentWhat {
	w := aiops.WhatFromEvidence(headline, evidence, started)
	if w != nil && w.Kind == aiops.WhatUnreachable && detector != nil {
		w.Host = detector.Target
	}
	return w
}

// withWhat 没有存下的旧事件（含折叠在下面的几起）按证据写一句：一页的证据一次读完
func (s *Store) withWhat(ctx context.Context, list []*aiops.Incident) {
	type lacking struct {
		started  time.Time
		detector *aiops.IncidentDetector
		set      func(*aiops.IncidentWhat)
	}
	missing := map[string][]lacking{}
	var ids []string
	need := func(id string, one lacking) {
		if missing[id] == nil {
			ids = append(ids, id)
		}
		missing[id] = append(missing[id], one)
	}
	refs := func(list []aiops.IncidentLinkRef) {
		for i := range list {
			if ref := &list[i]; ref.What == nil {
				need(ref.IncidentID, lacking{started: ref.StartedAt, detector: ref.Detector, set: func(w *aiops.IncidentWhat) { ref.What = w }})
			}
		}
	}
	for _, inc := range list {
		if inc.What == nil {
			need(inc.ID, lacking{inc.StartedAt, inc.Detector, func(w *aiops.IncidentWhat) { inc.What = w }})
		}
		refs(inc.Impacted)
		if inc.CoGroup != nil {
			refs(inc.CoGroup.Members)
		}
	}
	if len(ids) == 0 {
		return
	}
	signals, err := s.repo.SignalsOf(ctx, ids)
	if err != nil {
		log.Warn("读几起事件的证据失败，写不出出了什么事", "incidents", len(ids), "err", err)
		return
	}
	for id, waiting := range missing {
		evidence := BuildEvidence(signals[id])
		headline := BuildHeadline(evidence, 0)
		for _, one := range waiting {
			one.set(fromEvidence(headline, evidence, one.started, one.detector))
		}
	}
}

// HavingTimeline 这几起事件里，时间线上有过这一类记录的
func (s *Store) HavingTimeline(ctx context.Context, incidentIDs []string, eventType string) (map[string]bool, error) {
	return s.repo.HavingTimeline(ctx, incidentIDs, eventType)
}
