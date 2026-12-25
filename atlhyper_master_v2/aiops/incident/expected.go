package incident

import (
	"context"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// SetExpected 计划内的中断的起止有变（发布完成后截止时刻提前、期间又发布了一次）
func (s *Store) SetExpected(ctx context.Context, incidentID string, e aiops.ExpectedInterruption) {
	s.submit(ctx, pendingWrite{"更新计划内的中断 " + incidentID, func(ctx context.Context) error {
		return s.repo.SetExpected(ctx, incidentID, e.Ref, e.Label, e.Until)
	}})
}
