package actions

import (
	"context"
	"encoding/json"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// sayWaiting 刚建好的几份里还在等人批准的，合在一起告诉监听者一次。
// 自己执行了的不算（按现在的状态看，没执行成、留给人的算）；批准了也不会执行的（要去 git 或 HPA 里改）不是在等批准，也不算
func (s *PlanService) sayWaiting(ctx context.Context, incidentID string, created []*model.ActionPlan) {
	var waiting []aiops.WaitingPlan
	for _, p := range created {
		now, err := s.Get(ctx, p.ID)
		if err != nil {
			log.Warn("读刚建好的方案失败，按建好时的样子告诉人", "plan", p.ID, "err", err)
			now = p
		}
		if w, ok := waitingPlan(now); ok {
			w.ForIncident = incidentID
			waiting = append(waiting, w)
		}
	}
	if len(waiting) == 0 || incidentID == "" {
		return
	}
	s.tell(aiops.IncidentActivity{Kind: aiops.ActivityPlanWaiting, IncidentID: incidentID, At: s.now().UTC(), Actor: actorSystem, Waiting: waiting})
}

// waitingPlan 在等人批准、批准了就会执行的方案；不是的为 false
func waitingPlan(p *model.ActionPlan) (aiops.WaitingPlan, bool) {
	if p.Status != model.PlanProposed || (p.Argo != nil && p.Argo.Blocked) || p.HPA != nil {
		return aiops.WaitingPlan{}, false
	}
	change, err := json.Marshal(p.Change)
	if err != nil {
		log.Error("方案的改动写不成 JSON，没有告诉人它在等批准", "plan", p.ID, "err", err)
		return aiops.WaitingPlan{}, false
	}
	w := aiops.WaitingPlan{ID: p.ID, IncidentID: p.IncidentID, Title: p.Title, Target: p.Change.EntityKey(), Kind: p.Change.Kind, Change: string(change), Superseded: p.Source == model.PlanSourceInvestigation}
	if r := p.RepositoryChange; r != nil {
		w.Repository = &aiops.PlanRepository{From: r.From, To: r.To}
	}
	return w, true
}
