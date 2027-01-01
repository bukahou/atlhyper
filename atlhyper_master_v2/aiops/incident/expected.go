package incident

import (
	"context"
	"strconv"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// SetExpected 计划内的中断的起止有变（发布完成后截止时刻提前、期间又发布了一次）
func (s *Store) SetExpected(ctx context.Context, incidentID string, e aiops.ExpectedInterruption) {
	s.submit(ctx, pendingWrite{"更新计划内的中断 " + incidentID, func(ctx context.Context) error {
		return s.repo.SetExpected(ctx, incidentID, e.Ref, e.Label, e.Until)
	}})
}

// expectedOf 计划内开的事件；不是为 nil
func expectedOf(inc *database.AIOpsIncident) *aiops.IncidentExpected {
	if inc.ExpectedKind == "" {
		return nil
	}
	out := &aiops.IncidentExpected{Kind: inc.ExpectedKind, Label: inc.ExpectedLabel, Ref: inc.ExpectedRef, OverdueAt: inc.ExpectedOverdueAt}
	if inc.ExpectedUntil != nil {
		out.Until = *inc.ExpectedUntil
	}
	if inc.ExpectedKind == aiops.ExpectedKindWindow {
		if id, err := strconv.ParseInt(inc.ExpectedRef, 10, 64); err == nil {
			out.WindowID = &id // 维护时段记下的编号就是那一条的 id（expected.WindowJudge）
		}
	}
	return out
}
