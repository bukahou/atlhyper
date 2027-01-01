package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 方案挂的事件已经结束、同一个对象又另开了一起时：旧事件上的方案继续看完（达标、没法判照常记），但没达标也不自动改回——
// 这时改回会动到新事件正在看的对象，新事件的调查与它自己的方案都会被打断；写明原因，留给人定。

// reopenHold 查这个方案现在能不能自动改回：held = 原来的事件已关闭、同一对象另开了没关闭的一起（计划内的中断不算）；
// unknown = 查不出来（读库出错），这一轮先不改回。不挂事件的方案、没接上按对象找事件时都不拦
func (s *PlanService) reopenHold(plan *model.ActionPlan) (held, unknown bool) {
	if plan.IncidentID == "" || s.routing.Entities == nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	was, err := s.incidents.GetByID(ctx, plan.IncidentID)
	if err != nil {
		log.Warn("改回去之前读方案挂的事件失败，这一轮先不改回", "plan", plan.ID, "incident", plan.IncidentID, "err", err)
		return false, true
	}
	if !incidentClosed(was) {
		return false, false
	}
	subjects := map[string]bool{plan.Change.EntityKey(): true}
	if was != nil && was.Subject != "" {
		subjects[was.Subject] = true
	}
	keys := make([]string, 0, len(subjects))
	for k := range subjects {
		keys = append(keys, k)
	}
	rows, err := s.routing.Entities.ListByEntity(ctx, plan.ClusterID, keys, time.Time{})
	if err != nil {
		log.Warn("改回去之前查同一对象有没有另开事件失败，这一轮先不改回", "plan", plan.ID, "err", err)
		return false, true
	}
	for _, inc := range rows {
		if inc.ID != plan.IncidentID && subjects[inc.Subject] && !incidentClosed(inc) && !inc.IsExpected() {
			log.Info("原来的事件已结束、同一对象另开了一起，不自动改回", "plan", plan.ID, "incident", plan.IncidentID, "newer", inc.ID)
			return true, false
		}
	}
	return false, false
}
