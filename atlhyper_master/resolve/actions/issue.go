// issue.go 下发方案的指令并等结果；进程重启后接着等。

package actions

import (
	"context"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"

	"github.com/google/uuid"
)

// planRef 下发指令时要的方案信息：哪个集群、哪个方案、谁批准的；expect 指令期望改的对象（见 expectOf）
type planRef struct {
	clusterID, id, approvedBy string
	expect                    *command.TargetExpect
}

// refFor 按下发前核对用的那份快照定下指令期望的对象
func refFor(p *model.ActionPlan, snap *cluster.ClusterSnapshot) planRef {
	return planRef{clusterID: p.ClusterID, id: p.ID, approvedBy: p.ApprovedBy, expect: expectOf(p, snap)}
}

// issue 把改动变成指令入队（不等结果）。指令带上方案编号作下发者说明，人批准的带上这个人。
// 写操作只开放给 web 通道；AtlHyper 自己批准的方案（3 档）在指令历史里记来源 ai，执行、重发、改回去都是
func (s *PlanService) issue(ctx context.Context, plan planRef, c model.PlanChange, cmdID string, userID int64) error {
	action, params, err := c.Command()
	if err != nil {
		return err
	}
	req := &model.CreateCommandRequest{ClusterID: plan.clusterID, Action: action, Source: command.SourceWeb, UserID: userID,
		CommandID: cmdID, Issuer: "plan:" + plan.id, Expect: plan.expect,
		TargetKind: c.Target.Kind, TargetNamespace: c.Target.Namespace, TargetName: c.Target.Name}
	if plan.approvedBy == actorSystem {
		req.HistorySource = command.SourceAI
	}
	if params != nil {
		req.Params = params.ToParams()
	}
	_, err = s.cmds.CreateCommand(ctx, req)
	return err
}

// await 在后台等这条往前执行的指令的结果并迁状态（见 awaitResult、settle）
func (s *PlanService) await(id, cmdID string) { s.awaitResult(id, cmdID, s.settle) }

// awaitResult 在后台等这条指令的结果（最长 commandTimeout），交给 settle 迁状态。调用方已占住执行权
// （见 startApproved、adopt、rollback），由这里等完时放掉；等的期间观察循环不碰这个方案
func (s *PlanService) awaitResult(id, cmdID string, settle func(id, cmdID string, err error)) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.unmarkRunning(id)
		res, err := s.cmds.WaitCommandResult(s.ctx, cmdID, commandTimeout)
		if err == nil {
			err = failedResult(res)
		}
		settle(id, cmdID, err)
	}()
}

// markRunning 占住这个方案的执行权（本进程正在处理它）；已被占住时返回 false。
// 批准与观察循环的接手都先占它，占到的才能下发
func (s *PlanService) markRunning(id string) bool {
	s.runningMu.Lock()
	defer s.runningMu.Unlock()
	if s.running == nil {
		s.running = map[string]bool{}
	}
	if _, pending := s.pendingResults[id]; s.running[id] || pending {
		return false
	}
	s.running[id] = true
	return true
}

func (s *PlanService) unmarkRunning(id string) {
	s.runningMu.Lock()
	delete(s.running, id)
	s.runningMu.Unlock()
}

// isRunning 本进程正在处理这个方案，或它有还没写进库的执行结果
func (s *PlanService) isRunning(id string) bool {
	s.runningMu.Lock()
	defer s.runningMu.Unlock()
	_, pending := s.pendingResults[id]
	return s.running[id] || pending
}

// relaunch 重启前没做完、上一条指令确定没执行、对象还是原值的方案：用新的指令编号重新下发（以 atlhyper 的名义）。
// 下发前先记一步「接着做」带上新的指令编号（写不进就不发）：再重启时能按这个编号查到这一次。
// 入队了返回 true（执行权交给 await）；没入队记没下发（集群没有改动），返回 false，执行权仍在调用方
func (s *PlanService) relaunch(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	cmdID := uuid.NewString()
	if !s.transition(plan.ID, model.PlanExecuting, model.PlanExecuting, actorSystem, cmdID, model.PlanCodeResumed) {
		return false
	}
	if err := s.issue(s.ctx, refFor(plan, snap), plan.Change, cmdID, 0); err != nil {
		if s.ctx.Err() == nil {
			log.Warn("重新下发没能入队，记没下发", "plan", plan.ID, "err", err)
			s.settleStep(plan.ID, model.PlanExecuting, model.PlanFailed, cmdID, model.PlanCodeNotIssued)
		}
		return false
	}
	s.await(plan.ID, cmdID)
	return true
}

// executingCommand 方案「执行中」那一步下发的指令编号；没有时为空
func executingCommand(p *model.ActionPlan) string {
	for _, st := range p.Steps {
		if st.Status == model.PlanExecuting && st.CommandID != "" {
			return st.CommandID
		}
	}
	return ""
}
