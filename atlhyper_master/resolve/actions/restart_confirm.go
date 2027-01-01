package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// restartConfirmed 重启方案的效果能不能记在这次重启上：
//   - 拿到了执行回执：进观察那一步是等到成功结果记的（说明代码为空），或指令历史里这次方案下发过的某条指令后来记了成功（迟到的回执）；
//   - 或看到能对上这次下发的迹象：对象名下这一轮采到的 Pod 里有建于下发之后的（重启会按新模板重建 Pod）。
//
// 都没有（结果没回来、主控重启后接着观察、指令历史查不到或查出错）时为 false
func (s *PlanService) restartConfirmed(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	got, _ := s.hasReceipt(plan)
	return got || restartSeen(plan, snap)
}

// restartSeen 对象名下这一轮采到的 Pod 里有建于下发之后的
func restartSeen(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	if issuedAt := lastIssueAt(plan); !issuedAt.IsZero() && snap != nil && snap.OwnedPodsCollected(plan.Change.Target.Kind) {
		pods, _ := serviceresolve.Of(snap).PodsOwnedBy(plan.Change.Target.Namespace, plan.Change.Target.Kind, plan.Change.Target.Name)
		for _, p := range pods {
			if p.Summary.CreatedAt.After(issuedAt) {
				return true
			}
		}
	}
	return false
}

// hasReceipt 这次改动有没有 Agent 的执行回执：进观察那一步是带指令号的执行成功，或指令历史里之后记了成功（迟到的回执）。
// 没查到、而查历史出过错时一并返回错误（说不上有没有）
func (s *PlanService) hasReceipt(plan *model.ActionPlan) (bool, error) {
	if watchEntryCode(plan) == "" && watchEntryCommand(plan) != "" {
		return true, nil
	}
	return s.anyCommandSucceeded(plan)
}

// lateFailure 进观察时没有执行回执的方案，那条指令后来在历史里记了失败、或其实没交给过 Agent：返回指令号与该记的说明代码；没有时 code 为空串
func (s *PlanService) lateFailure(plan *model.ActionPlan) (cmdID, code string) {
	if watchEntryCode(plan) == "" {
		return "", "" // 等到成功的回执才进的观察
	}
	cmdID, _ = lastIssued(plan)
	prev, failCode := s.previousOutcome(plan.ID, cmdID)
	switch prev {
	case prevFailed:
		return cmdID, failCode
	case prevNotTaken:
		return cmdID, model.PlanCodeNotDelivered
	}
	return "", ""
}

// confirmedBy 非重启的改动下结论时（达标、没达标要改回），改动生效靠什么确认的：现值是方案设的值、有执行回执为 receipt，
// 没有回执为 current_value；重启与抓剖析（没有现值可比）、现值不是方案的值或读不到（结论不记在这次改动上）为空串
func (s *PlanService) confirmedBy(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) string {
	if plan.Change.Kind == model.ChangeRestart || plan.Change.IsReadOnly() {
		return ""
	}
	if match, known := currentMatches(snap, plan.Change); !known || !match {
		return ""
	}
	if got, _ := s.hasReceipt(plan); got {
		return model.PlanConfirmedByReceipt
	}
	return model.PlanConfirmedByCurrentValue
}

// watchEntryCode / watchEntryCommand 最后一次进入观察那一步（标记步不算）的说明代码与指令号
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
		if st := &plan.Steps[i]; st.Status == model.PlanWatching && !model.PlanWatchMarker(st.Code) {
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

// anyCommandSucceeded 这个方案步骤里记过的指令，指令历史里有没有哪条记了成功；没接上指令历史、查不到的按没有算，
// 没找到成功的、又有查出错的一并返回错误
func (s *PlanService) anyCommandSucceeded(plan *model.ActionPlan) (bool, error) {
	if s.records == nil {
		return false, nil
	}
	var failed error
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
			log.Warn("查指令历史失败", "plan", plan.ID, "command", st.CommandID, "err", err)
			failed = err
			continue
		}
		if row != nil && row.Status == command.StatusSuccess {
			return true, nil
		}
	}
	return false, failed
}
