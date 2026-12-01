package postmortem

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// Draft 见 Postmortems
func (s *Service) Draft(ctx context.Context, incidentID string) (*model.Postmortem, error) {
	if s.drafter == nil {
		return nil, model.ErrPostmortemNoDrafting
	}
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if !recovered(d.State) || row.Status == model.PostmortemConfirmed {
		return nil, model.ErrPostmortemState
	}
	if !s.startDraft(incidentID) {
		return nil, model.ErrPostmortemDrafting
	}
	return s.view(ctx, d, row)
}

// OnIncidentTransition 引擎的订阅回调（不阻塞）：升级过的事件进入恢复观察时，
// 补一行复盘记录；默认要复盘、还没有稿、档位在 1 以上时自动起草
func (s *Service) OnIncidentTransition(t aiops.IncidentTransition) {
	if t.Kind != aiops.TransitionRecoveryStarted || !t.ReachedIncident {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.onRecovered(t.IncidentID)
	}()
}

func (s *Service) onRecovered(incidentID string) {
	ctx, cancel := context.WithTimeout(s.ctx, draftTimeout)
	defer cancel()
	_, row, err := s.load(ctx, incidentID)
	if err != nil {
		log.Warn("读事件失败，没有补复盘记录", "incident", incidentID, "err", err)
		return
	}
	if row.Status != model.PostmortemNone || s.drafter == nil || s.level == nil {
		return
	}
	a, err := s.level.GetAutonomy(ctx)
	if err != nil {
		log.Warn("读档位失败，不自动起草复盘", "incident", incidentID, "err", err)
		return
	}
	if a.Level < model.AutonomyInvestigate {
		return // 0 档：只给四个时间和时间线，正文由人写
	}
	s.startDraft(incidentID)
}

// startDraft 在后台起草；同一起事件已在起草时返回 false
func (s *Service) startDraft(incidentID string) bool {
	s.mu.Lock()
	if s.drafting[incidentID] {
		s.mu.Unlock()
		return false
	}
	s.drafting[incidentID] = true
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.drafting, incidentID)
			s.mu.Unlock()
		}()
		select {
		case s.sem <- struct{}{}:
		case <-s.ctx.Done():
			return
		}
		defer func() { <-s.sem }()
		if err := s.draft(incidentID); err != nil {
			log.Warn("起草复盘失败", "incident", incidentID, "err", err)
		}
	}()
	return true
}

// draft 起草一份并存下；失败时把原因代码记在记录上（状态不变）
func (s *Service) draft(incidentID string) error {
	ctx, cancel := context.WithTimeout(s.ctx, draftTimeout)
	defer cancel()
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return err
	}
	times, err := s.times(ctx, d)
	if err != nil {
		return err
	}
	got, derr := s.drafter.DraftPostmortem(ctx, incidentID, times)
	// 起草可能花几分钟：存之前重读一次，这期间已经确认的复盘不覆盖
	save := context.WithoutCancel(ctx)
	if _, row, err = s.load(save, incidentID); err != nil {
		return err
	}
	if row.Status == model.PostmortemConfirmed {
		return nil
	}
	now := s.now().UTC()
	if derr != nil {
		row.DraftError, row.UpdatedAt = draftErrorCode(derr), now
		if err := s.repo.Save(save, row); err != nil {
			return fmt.Errorf("记下起草失败: %w", err)
		}
		return derr
	}
	if err := setContent(row, got.Sections, got.ActionItems); err != nil {
		return err
	}
	row.Status, row.DraftModel, row.DraftedAt, row.DraftError, row.UpdatedAt = model.PostmortemDraft, got.Model, now, "", now
	return s.repo.Save(save, row)
}
