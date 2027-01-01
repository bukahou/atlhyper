package incident

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// newUsualWrites 人认作了新的平时：关闭（原因不是恢复），时间线一条谁认的、认的是哪几项
func (s *Store) newUsualWrites(t aiops.IncidentTransition) []pendingWrite {
	what := aiops.NewUsualDetail{}
	if t.NewUsual != nil {
		what = *t.NewUsual
	}
	raw, _ := json.Marshal(what) // 字符串、数与时刻，编码不会失败
	id := t.IncidentID
	return []pendingWrite{
		s.peakRiskWrite(t),
		{"关闭事件 " + id, func(ctx context.Context) error { return s.repo.Resolve(ctx, id, t.At, aiops.CloseReasonNewUsual) }},
		s.timelineWrite(id, t.At, aiops.TimelineNewUsual, t.SubjectKey, string(raw)),
	}
}

// NoteNewUsualUndone 时间线记一条：认作新的平时被撤回了
func (s *Store) NoteNewUsualUndone(ctx context.Context, incidentID, entityKey string, at time.Time, what *aiops.NewUsualDetail) {
	raw, _ := json.Marshal(what)
	s.submit(ctx, s.timelineWrite(incidentID, at, aiops.TimelineNewUsualUndone, entityKey, string(raw)))
}
