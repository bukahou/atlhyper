// aiops_incident_rows.go 给列表里的事件补上：告警条件的名字、复盘、处理人、按方案恢复的情况与等着验证的方案。

package query

import (
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/model"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// withConditionNames 告警条件开立的事件补上条件的名字（条件表很小，一次读全）；没有接上条件表时不补
func (q *AIOpsQuery) withConditionNames(ctx context.Context, list []*aiops.Incident) error {
	if q.conditions == nil {
		return nil
	}
	need := false
	for _, inc := range list {
		need = need || inc.Source == database.IncidentSourceCondition
	}
	if !need {
		return nil
	}
	rows, err := q.conditions.List(ctx, "")
	if err != nil {
		return fmt.Errorf("读告警条件: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	for _, inc := range list {
		if inc.Source == database.IncidentSourceCondition {
			inc.ConditionName = names[inc.ConditionID]
		}
	}
	return nil
}

// withPostmortems 补上复盘状态：有记录用记录的，没有按严重度推默认值；还在进行的事件为空串
func (q *AIOpsQuery) withPostmortems(ctx context.Context, list []*aiops.Incident) error {
	if q.postmortems == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, 0, len(list))
	for _, inc := range list {
		ids = append(ids, inc.ID)
	}
	statuses, err := q.postmortems.Statuses(ctx, ids)
	if err != nil {
		return fmt.Errorf("读复盘状态: %w", err)
	}
	for _, inc := range list {
		if inc.State != aiops.StateRecovery && inc.State != aiops.StateStable {
			continue
		}
		if st, ok := statuses[inc.ID]; ok {
			inc.PostmortemStatus = st
		} else {
			inc.PostmortemStatus = model.PostmortemDefaultStatus(inc.Severity, inc.IsExpected())
		}
	}
	return nil
}

// withOwners 补上处理人（处理流程的表）；没有接上处理流程时不补
func (q *AIOpsQuery) withOwners(ctx context.Context, list []*aiops.Incident) error {
	if q.owners == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i, inc := range list {
		ids[i] = inc.ID
	}
	ownerships, err := q.owners.Ownerships(ctx, ids)
	if err != nil {
		return fmt.Errorf("读事件的处理人: %w", err)
	}
	now := time.Now()
	var recovered []*aiops.Incident // 没人认领就恢复了的：再看有没有达标的方案
	for _, inc := range list {
		active := inc.State == aiops.StateWarning || inc.State == aiops.StateIncident
		ownership := ownerships[inc.ID]
		inc.OwnerVersion = ownership.Version
		if o := ownership.Owner; o != nil {
			inc.Owner = &aiops.IncidentOwner{UserID: o.UserID, Name: o.Name, ClaimedAt: o.ClaimedAt, Awaiting: o.Awaiting}
			inc.OwnerStatus = aiops.OwnerClaimed
			if o.Awaiting {
				inc.OwnerStatus = aiops.OwnerAwaiting
			}
			continue
		}
		if !active && inc.Recovery().Lost {
			inc.OwnerStatus = aiops.OwnerLostClosed
			continue
		}
		if !active && inc.Recovery().NewUsual { // 没有恢复，不说自己恢复的
			inc.OwnerStatus = aiops.OwnerUnclaimed
			continue
		}
		if inc.IsExpected() { // 不通知，也就没有「通知发出去多久了」
			inc.OwnerStatus = aiops.OwnerNotNeeded
			continue
		}
		if !active {
			inc.OwnerStatus = aiops.OwnerSelfRecovered
			recovered = append(recovered, inc)
			continue
		}
		inc.OwnerStatus = aiops.OwnerUnclaimed
		if q.deliveries == nil {
			continue
		}
		first, err := database.FirstDeliveredAt(ctx, q.deliveries, alert.IncidentFingerprint(inc.ID), alert.NeedsResponseKind)
		if err != nil {
			return fmt.Errorf("读事件的送达记录: %w", err)
		}
		if !first.IsZero() {
			w := int64(now.Sub(first).Seconds())
			inc.WaitingSeconds = &w
		}
	}
	return q.withPlanRecovery(ctx, recovered)
}

// withPlanRecovery 没人认领就恢复了的事件里，有达标的方案的改成「按方案恢复」，带上几份、哪些人批准的（按批准先后去重）、有没有 AtlHyper 自己执行的。
// 只算动过对象的方案：抓剖析只读，做成了也不是它让事件恢复的；种类认不出的不算。
// 知道改动执行过、事件在那之后才恢复的才算按方案恢复；都说不清的记成 plan_unclear（与方案详情的三件事同一个判断，actions.FactsOf）
func (q *AIOpsQuery) withPlanRecovery(ctx context.Context, recovered []*aiops.Incident) error {
	if q.plans == nil || len(recovered) == 0 {
		return nil
	}
	ids := make([]string, len(recovered))
	for i, inc := range recovered {
		ids[i] = inc.ID
	}
	rows, err := q.plans.List(ctx, database.ActionPlanQuery{IncidentIDs: ids, Statuses: []string{model.PlanSucceeded}})
	if err != nil {
		return fmt.Errorf("读事件的方案: %w", err)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ApprovedAt.Before(rows[j].ApprovedAt) })
	byIncident := map[string]*aiops.IncidentPlanRecovery{}
	recovery := map[string]aiops.IncidentRecovery{}
	for _, inc := range recovered {
		recovery[inc.ID] = inc.Recovery()
	}
	for _, r := range rows {
		var change model.PlanChange
		if json.Unmarshal([]byte(r.ChangeJSON), &change) != nil || !change.ChangesTarget() {
			continue
		}
		rec := byIncident[r.IncidentID]
		if rec == nil {
			rec = &aiops.IncidentPlanRecovery{ApprovedBy: []string{}}
			byIncident[r.IncidentID] = rec
		}
		rec.Plans++
		steps, err := q.plans.Steps(ctx, r.ID)
		if err != nil {
			return fmt.Errorf("读方案 %s 的步骤: %w", r.ID, err)
		}
		if facts, err := actions.FactsOf(r, steps, recovery[r.IncidentID]); err != nil || facts.Recovery != model.PlanRecoveryAfter {
			rec.Unclear++
		}
		switch {
		case r.ApprovedBy == model.PlanActorSystem:
			rec.Auto = true
		case r.ApprovedBy != "" && !slices.Contains(rec.ApprovedBy, r.ApprovedBy):
			rec.ApprovedBy = append(rec.ApprovedBy, r.ApprovedBy)
		}
	}
	for _, inc := range recovered {
		if rec, ok := byIncident[inc.ID]; ok {
			inc.OwnerStatus, inc.PlanRecovery = aiops.OwnerPlanRecovered, rec
			if rec.Unclear == rec.Plans {
				inc.OwnerStatus = aiops.OwnerPlanUnclear
			}
		}
	}
	return nil
}

// withPlansToVerify 补上各起事件上几份已结束的方案待核实；没接上方案时不补
func (q *AIOpsQuery) withPlansToVerify(ctx context.Context, list []*aiops.Incident) error {
	if q.plans == nil || len(list) == 0 {
		return nil
	}
	byID := map[string]*aiops.Incident{}
	ids := make([]string, 0, len(list))
	for _, inc := range list {
		inc.PlansToVerify = 0
		byID[inc.ID], ids = inc, append(ids, inc.ID)
	}
	rows, err := q.plans.List(ctx, database.ActionPlanQuery{IncidentIDs: ids, ToVerify: true, NotStatuses: model.PlanOpenStatuses})
	if err != nil {
		return fmt.Errorf("读事件上待核实的方案: %w", err)
	}
	for _, r := range rows {
		if inc := byID[r.IncidentID]; inc != nil {
			inc.PlansToVerify++
		}
	}
	return nil
}
