package postmortem

import (
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/database"
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/model"
)

// Draft 见 Postmortems
func (s *Service) Draft(ctx context.Context, incidentID string, by toolbase.Actor) (*model.Postmortem, error) {
	if s.drafter == nil {
		return nil, model.ErrPostmortemNoDrafting
	}
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if !ended(d.State) || row.Status == model.PostmortemConfirmed {
		return nil, model.ErrPostmortemState
	}
	if !s.startDraft(incidentID, &by) {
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
		s.onRecovered(t)
	}()
}

func (s *Service) onRecovered(t aiops.IncidentTransition) {
	incidentID := t.IncidentID
	ctx, cancel := context.WithTimeout(s.ctx, draftTimeout)
	defer cancel()
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		log.Warn("读事件失败，没有补复盘记录", "incident", incidentID, "err", err)
		return
	}
	if row.Status != model.PostmortemNone {
		return
	}
	if quickSelfRecovered(d, t) {
		s.markAutoSkipped(ctx, row, model.PostmortemSkipShortSelfRecovered)
		return
	}
	if coveredByRepresentative(d) {
		s.markAutoSkipped(ctx, row, model.PostmortemSkipCoGroupRepresentative)
		return
	}
	if s.drafter == nil || s.level == nil {
		return
	}
	ns := d.SubjectNamespace
	if ns == "" {
		ns, _, _ = aiops.SplitEntityKey(d.Subject)
	}
	if s.testTools.HasNamespace(ns) {
		log.Info("主体在测试工具名单里，不自动起草复盘", "incident", incidentID)
		return
	}
	if g := d.CoGroup; g != nil && !g.Representative {
		// 组员里不归代表管的（同一次发布里比代表更重的）：照旧不自动起草，留在等复盘里（人可以在这一起起草）
		log.Info("同一组只自动起草代表的复盘，这一起不起草", "incident", incidentID, "group", g.ID)
		return
	}
	if d.RootIncidentID != "" {
		// 按依赖路径归到源头下的：复盘在源头那一起（源头的复盘把受影响的各起算进影响；人仍可以在这一起起草）
		log.Info("归到源头下的事件不自动起草复盘，复盘见源头", "incident", incidentID, "root", d.RootIncidentID)
		return
	}
	if !s.autoDraftAllowed(ctx, incidentID) {
		return // 0 档：只给四个时间和时间线，正文由人写
	}
	s.startDraft(incidentID, nil) // 自动起草：AtlHyper 自己
}

// autoDraftAllowed 现在这一档能不能自动起草（调模型）；读不到档位时不起草
func (s *Service) autoDraftAllowed(ctx context.Context, incidentID string) bool {
	if s.level == nil {
		return false
	}
	ok, err := s.level.AutoModelCallsAllowed(ctx)
	if err != nil {
		log.Warn("读档位失败，不自动起草复盘", "incident", incidentID, "err", err)
		return false
	}
	return ok
}

// startDraft 在后台起草；同一起事件已在起草时返回 false。by 为 nil = 自动起草
func (s *Service) startDraft(incidentID string, by *toolbase.Actor) bool {
	s.mu.Lock()
	if s.drafting[incidentID] {
		s.mu.Unlock()
		return false
	}
	s.drafting[incidentID] = true
	s.mu.Unlock()
	// 起草前的样子在这里同步记下（不在后台取）：开始起草之后人做的改动才认得出来
	before := ""
	if _, row, err := s.load(s.ctx, incidentID); err == nil {
		before = touchedBy(row)
	}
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
		if err := s.draft(incidentID, before, by); err != nil {
			log.Warn("起草复盘失败", "incident", incidentID, "err", err)
		}
	}()
	return true
}

// draft 起草一份并存下；失败时把原因代码记在记录上（状态不变）
func (s *Service) draft(incidentID, before string, by *toolbase.Actor) error {
	ctx, cancel := context.WithTimeout(s.ctx, draftTimeout)
	defer cancel()
	d, _, err := s.load(ctx, incidentID)
	if err != nil {
		return err
	}
	times, err := s.times(ctx, d)
	if err != nil {
		return err
	}
	// 自动起草可能排过队：调模型之前再看一次档位（这期间改成 0 档的不再起草）
	if by == nil && !s.autoDraftAllowed(ctx, incidentID) {
		log.Info("档位已改成只看，不再自动起草复盘", "incident", incidentID)
		return nil
	}
	got, derr := s.drafter.DraftPostmortem(ctx, incidentID, times, by)
	// 起草可能花几分钟：存之前重读一次。这期间人确认了、标了「不需要」、或改了正文的（状态与正文和起草前不一样），新稿一律不覆盖。
	// ⛔ 不按「现在是不是不需要」判：按严重度默认「不需要」的事件，人点了起草就是要这份稿
	save := context.WithoutCancel(ctx)
	_, row, err := s.load(save, incidentID)
	if err != nil {
		return err
	}
	if touchedBy(row) != before {
		log.Info("起草期间复盘被人改过，新稿不覆盖", "incident", incidentID)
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
	row.Status, row.DraftModel, row.DraftedAt, row.DraftError, row.UpdatedAt, row.SkipReason = model.PostmortemDraft, got.Model, now, "", now, ""
	return s.repo.Save(save, row)
}

// touchedBy 复盘记录里人能改动的部分（状态与正文）；起草前后不一样就是这期间被人改过
func touchedBy(row *database.IncidentPostmortem) string {
	return row.Status + "\x00" + row.SectionsJSON + "\x00" + row.ItemsJSON
}

// quickSelfRecovered 很快自己恢复的：累计异常不到 model.PostmortemQuickRecoverySeconds（时长不知道的不算）、时间线里没有人认领或转交过、
// 没有批准或执行过方案、不是因为对象被删而进入恢复观察的
func quickSelfRecovered(d *aiops.IncidentDetail, t aiops.IncidentTransition) bool {
	if t.SubjectGone || d.EndUnknown || d.ActiveSeconds <= 0 || d.ActiveSeconds >= model.PostmortemQuickRecoverySeconds {
		return false
	}
	for _, row := range d.Timeline {
		switch row.EventType {
		case aiops.TimelineClaimed, aiops.TimelineHandedOff, aiops.TimelinePlanApproved, aiops.TimelinePlanExecuted:
			return false
		}
	}
	return true
}

// coveredByRepresentative 同一组里不是代表的这一起，复盘在代表那一起：组的种类都算（同一时刻、副本、节点、同一次发布），
// 只有同一次发布里比代表更重的不算（这种组员的自动调查单独做，见 cogroup.ReleaseMemberHeavier）；
// 读不到代表的严重度时也不算（照旧留在等复盘里）
func coveredByRepresentative(d *aiops.IncidentDetail) bool {
	g := d.CoGroup
	if g == nil || g.Representative || g.ID == "" || g.ID == d.ID {
		return false
	}
	if g.Kind != model.CoGroupKindRelease {
		return true
	}
	for _, m := range g.Members {
		if m.IncidentID == g.ID {
			return !cogroup.ReleaseMemberHeavier(d.Severity, m.Severity)
		}
	}
	return false
}

// markAutoSkipped 复盘标成「不需要」，记下原因码（人仍可以起草；不调模型，与档位无关）
func (s *Service) markAutoSkipped(ctx context.Context, row *database.IncidentPostmortem, reason string) {
	row.Status, row.SkipReason, row.UpdatedAt = model.PostmortemSkipped, reason, s.now().UTC()
	if err := s.repo.Save(ctx, row); err != nil {
		log.Warn("标复盘不需要失败", "incident", row.IncidentID, "reason", reason, "err", err)
		return
	}
	log.Info("复盘标为不需要", "incident", row.IncidentID, "reason", reason)
}
