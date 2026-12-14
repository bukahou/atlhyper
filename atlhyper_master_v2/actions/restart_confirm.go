package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// restartConfirmed 重启方案的效果能不能记在这次重启上：
//   - 拿到了执行回执：进观察那一步是等到成功结果记的（说明代码为空），或指令历史里这次方案下发过的某条指令后来记了成功（迟到的回执）；
//   - 或看到能对上这次下发的迹象：对象名下这一轮采到的 Pod 里有建于下发之后的（重启会按新模板重建 Pod）。
//
// 都没有（结果没回来、主控重启后接着观察、指令历史查不到或查出错）时为 false
func (s *PlanService) restartConfirmed(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	if watchEntryCode(plan) == "" && watchEntryCommand(plan) != "" {
		return true
	}
	if issuedAt := lastIssueAt(plan); !issuedAt.IsZero() && snap != nil && snap.OwnedPodsCollected(plan.Change.Target.Kind) {
		pods, _ := snap.PodsOwnedBy(plan.Change.Target.Namespace, plan.Change.Target.Kind, plan.Change.Target.Name)
		for _, p := range pods {
			if p.Summary.CreatedAt.After(issuedAt) {
				return true
			}
		}
	}
	return s.anyCommandSucceeded(plan)
}

// watchEntryCode / watchEntryCommand 最后一次进入观察那一步（滚动完成那一步不算）的说明代码与指令号
func watchEntryCode(plan *model.ActionPlan) string {
	if st := watchEntryStep(plan); st != nil {
		return st.Code
	}
	return ""
}

func watchEntryCommand(plan *model.ActionPlan) string {
	if st := watchEntryStep(plan); st != nil {
		return st.CommandID
	}
	return ""
}

func watchEntryStep(plan *model.ActionPlan) *model.PlanStep {
	for i := len(plan.Steps) - 1; i >= 0; i-- {
		if st := &plan.Steps[i]; st.Status == model.PlanWatching && st.Code != model.PlanCodeRolloutDone {
			return st
		}
	}
	return nil
}

// lastIssueAt 最后一次进入执行中的时刻（批准，或接手时记的那一步）；没有时为零值
func lastIssueAt(plan *model.ActionPlan) time.Time {
	var at time.Time
	for _, st := range plan.Steps {
		if st.Status == model.PlanExecuting {
			if t, err := time.Parse(time.RFC3339, st.At); err == nil {
				at = t
			}
		}
	}
	return at
}

// anyCommandSucceeded 这个方案步骤里记过的指令，指令历史里有没有哪条记了成功；没接上指令历史、查不到、查出错都按没有算
func (s *PlanService) anyCommandSucceeded(plan *model.ActionPlan) bool {
	if s.records == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	seen := map[string]bool{}
	for _, st := range plan.Steps {
		if st.CommandID == "" || seen[st.CommandID] {
			continue
		}
		seen[st.CommandID] = true
		row, err := s.records.GetByCommandID(ctx, st.CommandID)
		if err != nil {
			log.Warn("查指令历史失败，按没有回执算", "plan", plan.ID, "command", st.CommandID, "err", err)
			continue
		}
		if row != nil && row.Status == command.StatusSuccess {
			return true
		}
	}
	return false
}
