// atlhyper_master_v2/model/plan_change_problems.go
// 改动不合格的各处：Validate 只返回第一处（原来的说法），Problems 一次列全（交报告的退回说明按它写话）
package model

import (
	"errors"
	"fmt"
	"slices"

	"AtlHyper/model_v3/command"
)

// 改动这一层的不合格类别（参数这一层的见 command.Problem*）
const (
	ChangeProblemTargetKind  = "target_kind"  // 这类对象不能做这种改动（或对象类型不认得）
	ChangeProblemUnknownKind = "unknown_kind" // 不认得的改动类型
	ChangeProblemNotForKind  = "not_for_kind" // 这种改动不带的字段带了（rollback_image 只带 container）
)

// ChangeProblemCodes 改动这一层的全部类别
var ChangeProblemCodes = []string{ChangeProblemTargetKind, ChangeProblemUnknownKind, ChangeProblemNotForKind}

// Problems 改动不合格的各处，按对象、改动类型、参数的顺序；规则与 Validate 同一套（Validate 返回第一处）。
// Field 是改动里的位置（target.kind、container、limits.memory ……；整份改动的问题为空串）
func (c PlanChange) Problems() []command.Problem {
	var problems []command.Problem
	kindOK := slices.Contains(PlanTargetKinds, c.Target.Kind)
	if !kindOK {
		problems = append(problems, command.Problem{Field: "target.kind", Code: ChangeProblemTargetKind, Value: c.Target.Kind,
			Err: fmt.Errorf("target.kind 只能是 %v，收到 %q", PlanTargetKinds, c.Target.Kind)})
	}
	missing := errors.New("target.namespace 与 target.name 都要给")
	if c.Target.Namespace == "" {
		problems = append(problems, command.Problem{Field: "target.namespace", Code: command.ProblemRequired, Err: missing})
	}
	if c.Target.Name == "" {
		problems = append(problems, command.Problem{Field: "target.name", Code: command.ProblemRequired, Err: missing})
	}
	for _, p := range command.TargetProblems(c.Target.Namespace, c.Target.Name) {
		p.Field = "target." + p.Field
		problems = append(problems, p)
	}
	action, params, err := c.Command()
	if err != nil {
		return append(problems, command.Problem{Field: "kind", Code: ChangeProblemUnknownKind, Value: c.Kind, Err: err})
	}
	if kindOK {
		if err := command.CheckTargetKind(action, c.Target.Kind); err != nil {
			problems = append(problems, command.Problem{Field: "target.kind", Code: ChangeProblemTargetKind, Value: c.Target.Kind, Err: err})
		}
	}
	if c.Kind == ChangeRollbackImage {
		return append(problems, c.rollbackProblems(kindOK)...)
	}
	if v, ok := params.(interface{ Problems() []command.Problem }); ok {
		problems = append(problems, v.Problems()...)
	}
	return problems
}

// rollbackProblems 回到上一次的镜像：只对有版本历史的对象、容器必填、请求里不给镜像（建方案时从历史里定，见 actions）
func (c PlanChange) rollbackProblems(kindOK bool) []command.Problem {
	var problems []command.Problem
	if kindOK && !slices.Contains(RollbackKinds, c.Target.Kind) {
		problems = append(problems, command.Problem{Field: "target.kind", Code: ChangeProblemTargetKind, Value: c.Target.Kind,
			Err: fmt.Errorf("rollback_image 只能对 %v 做（要有版本历史），收到 %q", RollbackKinds, c.Target.Kind)})
	}
	if c.Container == "" {
		problems = append(problems, command.Problem{Field: "container", Code: command.ProblemRequired, Err: errors.New("rollback_image 要给 container")})
	}
	if c.Image != "" || c.Replicas != nil || len(c.Requests) > 0 || len(c.Limits) > 0 {
		problems = append(problems, command.Problem{Code: ChangeProblemNotForKind, Err: errors.New("rollback_image 只带 container（镜像由版本历史定）")})
	}
	return problems
}
