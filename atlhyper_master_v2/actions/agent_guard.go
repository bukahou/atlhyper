package actions

import (
	"encoding/json"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 下发写指令时带上期望改的对象（UID 与 generation），Agent 真正写之前自己再读一次对象比对，不是期望的那一个就不写、
// 回报失败类别 target_replaced / target_changed。方案按它记说明代码，与主控自己核对出的同一套（见 identity.go）。
// 旧版 Agent 不认识期望、照旧执行；旧版 Master 不带期望，新版 Agent 照旧执行

// expectOf 下发写指令时期望改的对象：UID 取方案记下的（改版前没记的取快照里的——下发前各处已按这份快照核对过是方案的那一个）；
// generation 取这份快照里的（旧版 Agent 不带时不填，Agent 就不比）。快照里没有这个对象时只带方案记下的 UID；
// 什么都没有时为 nil（不核对，与改版前一样）
func expectOf(p *model.ActionPlan, snap *cluster.ClusterSnapshot) *command.TargetExpect {
	if p.Change.IsReadOnly() {
		return nil
	}
	e := &command.TargetExpect{UID: p.TargetUID}
	t := p.Change.Target
	if w := findWorkload(snap, t.Kind, t.Namespace, t.Name); w != nil {
		if e.UID == "" {
			e.UID = w.uid
		}
		if w.generation > 0 {
			g := w.generation
			e.Generation = &g
		}
	}
	if e.IsZero() {
		return nil
	}
	return e
}

// agentFailure Agent 回报执行失败；code 是它给的失败类别（旧版 Agent 不带为空串）
type agentFailure struct{ code, msg string }

func (e *agentFailure) Error() string { return "Station 执行失败: " + e.msg }

// errWriteUnverified Agent 说写没写上分不清（command.CodeWriteUnverified）：与等不到结果一样按结果未知处理
var errWriteUnverified = errors.New("Station 没法确认写没写上")

// failedResult 把失败的执行结果变成错误（成功时为 nil）
func failedResult(res *command.Result) error {
	if res.Success {
		return nil
	}
	if res.Code == command.CodeWriteUnverified {
		return fmt.Errorf("%w: %s", errWriteUnverified, res.Error)
	}
	return &agentFailure{code: res.Code, msg: res.Error}
}

// failurePlanCode Agent 回报的失败类别 → 方案这一步的说明代码：写之前核对出对象不是期望的那一个时按核对的结论记，其余记指令失败
func failurePlanCode(code string) string {
	switch code {
	case command.CodeTargetReplaced:
		return model.PlanCodeTargetReplaced
	case command.CodeTargetChanged:
		return model.PlanCodeTargetChanged
	}
	return model.PlanCodeCommandFailed
}

// errPlanCode 执行失败的错误 → 说明代码（不是 Agent 回报的失败记指令失败）
func errPlanCode(err error) string {
	var af *agentFailure
	if errors.As(err, &af) {
		return failurePlanCode(af.code)
	}
	return model.PlanCodeCommandFailed
}

// storedFailurePlanCode 指令历史里存的执行结论 → 说明代码（读不出类别时记指令失败）
func storedFailurePlanCode(stored string) string {
	var r command.Result
	if stored == "" || json.Unmarshal([]byte(stored), &r) != nil {
		return model.PlanCodeCommandFailed
	}
	return failurePlanCode(r.Code)
}

// rollbackFailedStatus 改回去的指令失败记哪个状态：Agent 核对出对象不是期望的那一个时，与主控自己核对出重建、
// 别处改过一样记失败（对象已不是方案改的那个样子，改回去无从谈起）；其余记改回去失败
func rollbackFailedStatus(code string) string {
	switch code {
	case model.PlanCodeTargetReplaced, model.PlanCodeTargetChanged:
		return model.PlanFailed
	}
	return model.PlanRollbackFailed
}
