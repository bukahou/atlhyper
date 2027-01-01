package actions

import (
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func toRow(p *model.ActionPlan, now time.Time) (*database.ActionPlan, error) {
	change, err := json.Marshal(p.Change)
	if err != nil {
		return nil, fmt.Errorf("序列化改动: %w", err)
	}
	criteria, err := json.Marshal(p.Criteria)
	if err != nil {
		return nil, fmt.Errorf("序列化成功条件: %w", err)
	}
	var reason string
	if p.Reason != nil {
		b, err := json.Marshal(p.Reason)
		if err != nil {
			return nil, fmt.Errorf("序列化理由: %w", err)
		}
		reason = string(b)
	}
	var evidence string
	if p.Evidence != nil {
		b, err := json.Marshal(p.Evidence)
		if err != nil {
			return nil, fmt.Errorf("序列化依据: %w", err)
		}
		evidence = string(b)
	}
	return &database.ActionPlan{ID: p.ID, ClusterID: p.ClusterID, IncidentID: p.IncidentID, Source: p.Source, ReportID: p.ReportID, ReasonJSON: reason,
		Title: p.Title, Rationale: p.Rationale, ChangeJSON: string(change), CriteriaJSON: string(criteria), CriteriaNote: p.CriteriaNote, WatchSeconds: p.WatchSeconds,
		Reversible: p.Reversible, Status: p.Status, TargetKey: p.Change.EntityKey(), CreatedAt: now, UpdatedAt: now,
		TargetUID: p.TargetUID, TargetCreatedAt: p.TargetCreatedAt, AfterRollback: p.AfterRollback, NeedsVerification: p.NeedsVerification, EvidenceJSON: evidence}, nil
}

func fromRow(r *database.ActionPlan) (*model.ActionPlan, error) {
	p := &model.ActionPlan{ID: r.ID, ClusterID: r.ClusterID, IncidentID: r.IncidentID, Source: r.Source, ReportID: r.ReportID,
		Title: r.Title, Rationale: r.Rationale, WatchSeconds: r.WatchSeconds, Reversible: r.Reversible, Status: r.Status, CriteriaNote: r.CriteriaNote,
		CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: r.UpdatedAt.UTC().Format(time.RFC3339), ApprovedBy: r.ApprovedBy,
		Criteria: []model.PlanCriterion{}, Steps: []model.PlanStep{}, Gaps: []model.PlanNeedGap{}, PreviousUnverified: []model.PlanUnverified{},
		TargetUID: r.TargetUID, TargetCreatedAt: r.TargetCreatedAt, AfterRollback: r.AfterRollback, NeedsVerification: r.NeedsVerification}
	if !r.ApprovedAt.IsZero() {
		p.ApprovedAt = r.ApprovedAt.UTC().Format(time.RFC3339)
	}
	if err := json.Unmarshal([]byte(r.ChangeJSON), &p.Change); err != nil {
		return nil, fmt.Errorf("方案 %s 的改动: %w", r.ID, err)
	}
	if err := json.Unmarshal([]byte(r.CriteriaJSON), &p.Criteria); err != nil {
		return nil, fmt.Errorf("方案 %s 的成功条件: %w", r.ID, err)
	}
	for i := range p.Criteria {
		if p.Criteria[i].Source == "" { // 按事件推条件之前建的方案：只有默认的两条
			p.Criteria[i].Source = model.CriterionSourceDefault
		}
	}
	p.WatchFrom = model.WatchFromOf(p.Criteria)
	if r.ReasonJSON != "" {
		p.Reason = &model.Phrase{}
		if err := json.Unmarshal([]byte(r.ReasonJSON), p.Reason); err != nil {
			return nil, fmt.Errorf("方案 %s 的理由: %w", r.ID, err)
		}
	}
	if r.EvidenceJSON != "" {
		if err := json.Unmarshal([]byte(r.EvidenceJSON), &p.Evidence); err != nil {
			return nil, fmt.Errorf("方案 %s 的依据: %w", r.ID, err)
		}
	}
	if r.BeforeJSON != "" {
		p.Before = &model.PlanChange{}
		if err := json.Unmarshal([]byte(r.BeforeJSON), p.Before); err != nil {
			return nil, fmt.Errorf("方案 %s 的原值: %w", r.ID, err)
		}
	}
	gaps, err := parseGaps(r.ApprovalGapsJSON)
	if err != nil {
		return nil, fmt.Errorf("方案 %s 批准时缺的几项: %w", r.ID, err)
	}
	p.ApprovalGaps = gaps
	return p, nil
}
