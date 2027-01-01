package actions

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 改动执行之后，对象被别处接管就停下交给人：方案改过的字段又被别人写过（哪怕写回了同样的值）、对象换过、归 HPA 或 Argo CD 管。
// 「又被写过」不能只比现值：改走再改回来的看不出来。写指令在对象上留了标记（command.AnnotationCommandID，与改动同一次写入），
// Agent 把标记与各字段现在归谁写报上来：标记是这个方案的、字段却归别人 → 之后被别人写过。旧版 Agent 不报字段时只能比现值

// movedOn 方案改的对象在它的指令写过之后被别处接管、或要改的容器没了时，返回停下的说明代码与是谁；没有、说不上时 code 为空串。
// 只看这一轮真采到、start 之后取的快照；重启没有要守的字段，不看
func (s *PlanService) movedOn(plan *model.ActionPlan, snap *cluster.ClusterSnapshot, start time.Time) (code string, by *model.PlanTakenOver) {
	if plan.Change.Kind == model.ChangeRestart || !judgeable(snap, s.now(), plan.Change.Target) || !freshSince(snap, start) {
		return "", nil
	}
	if by := replacedBy(plan, snap); by != nil {
		return model.PlanCodeTargetReplaced, by
	}
	if containerGone(snap, plan.Change) {
		return model.PlanCodeContainerGone, nil
	}
	if by := s.rewrittenBy(plan, snap); by != nil {
		return model.PlanCodeChangedElsewhere, by
	}
	return "", nil
}

// replacedBy 对象被删掉重建过时：新对象的创建时刻；没有为 nil
func replacedBy(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) *model.PlanTakenOver {
	if !targetReplaced(plan, snap) {
		return nil
	}
	t := plan.Change.Target
	return &model.PlanTakenOver{Kind: model.PlanTakenByReplaced, At: stampOf(findWorkload(snap, t.Kind, t.Namespace, t.Name).createdAt)}
}

// containerGone 对象还在、要改的容器不在了（改名或删掉）
func containerGone(snap *cluster.ClusterSnapshot, c model.PlanChange) bool {
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	return w != nil && c.ChangesContainer() && w.container(c.Container) == nil
}

// goneCode 比不了现值时该记的说明代码：容器没了，或对象不在
func goneCode(snap *cluster.ClusterSnapshot, c model.PlanChange) string {
	if containerGone(snap, c) {
		return model.PlanCodeContainerGone
	}
	return model.PlanCodeTargetMissing
}

// rewrittenBy 方案的指令写过之后，它改的字段又被谁写过；没有、说不上（没有标记、Agent 不报字段）时为 nil
func (s *PlanService) rewrittenBy(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) *model.PlanTakenOver {
	t := plan.Change.Target
	w := findWorkload(snap, t.Kind, t.Namespace, t.Name)
	if w == nil {
		return nil
	}
	mark := w.annotations[command.AnnotationCommandID]
	if mark == "" {
		return nil
	}
	if !slices.ContainsFunc(plan.Steps, func(st model.PlanStep) bool { return st.CommandID == mark }) {
		return s.rewrittenByCommand(plan, w, mark)
	}
	ours := cluster.ManagerOf(w.managers, cluster.FieldAnnotation(command.AnnotationCommandID))
	if ours == nil {
		return nil
	}
	for _, field := range fieldsOf(plan.Change) {
		// 写回同样的值时，各管理者都不丢这个字段，只有真改过值的才把它从别人那里拿走；一起管着的（服务端 Apply）按最后写的算
		last := cluster.ManagerOf(w.managers, field)
		if last == nil || sameManager(last, ours) || last.Time == nil || ours.Time == nil || last.Time.Before(*ours.Time) {
			continue
		}
		return &model.PlanTakenOver{Kind: model.PlanTakenByWriter, By: last.Manager, At: stampOf(*last.Time)}
	}
	return nil
}

func sameManager(a, b *cluster.FieldManager) bool {
	return a.Manager == b.Manager && a.Operation == b.Operation && a.Subresource == b.Subresource
}

// rewrittenByCommand 对象上最近的标记是 AtlHyper 别的指令（在页面上直接操作的）：比方案的指令晚、改的又是同一个字段时算接管。
// 查不到那条指令改了什么时按改了算
func (s *PlanService) rewrittenByCommand(plan *model.ActionPlan, w *workload, mark string) *model.PlanTakenOver {
	at, err := time.Parse(time.RFC3339Nano, w.annotations[command.AnnotationCommandIssuedAt])
	if err != nil || !at.After(lastIssueAt(plan)) {
		return nil // 比方案的指令早：方案这一条还没写上去（或写没写上说不清）
	}
	if s.records != nil {
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
		defer cancel()
		if row, err := s.records.GetByCommandID(ctx, mark); err == nil && row != nil && !commandTouches(row, plan.Change) {
			return nil
		}
	}
	return &model.PlanTakenOver{Kind: model.PlanTakenByCommand, By: mark, At: stampOf(at)}
}

// commandTouches 这条指令改不改方案改的那几个字段（参数读不出来按改算）
func commandTouches(row *database.CommandHistory, c model.PlanChange) bool {
	var params struct {
		Container string `json:"container"`
	}
	sameContainer := func() bool {
		return json.Unmarshal([]byte(row.Params), &params) != nil || params.Container == "" || params.Container == c.Container
	}
	switch row.Action {
	case command.ActionRestart:
		return false
	case command.ActionScale:
		return c.Kind == model.ChangeScale
	case command.ActionUpdateImage:
		return (c.Kind == model.ChangeUpdateImage || c.Kind == model.ChangeRollbackImage) && sameContainer()
	case command.ActionSetResources:
		return c.Kind == model.ChangeSetResources && sameContainer()
	}
	return true
}

// fieldsOf 改动改的是哪几个字段（写法与 Agent 报上来的一致）
func fieldsOf(c model.PlanChange) []string {
	switch c.Kind {
	case model.ChangeScale:
		return []string{cluster.FieldReplicas}
	case model.ChangeUpdateImage, model.ChangeRollbackImage:
		return []string{cluster.FieldImage(c.Container)}
	case model.ChangeSetResources:
		var out []string
		for part, values := range map[string]map[string]string{"requests": c.Requests, "limits": c.Limits} {
			for k := range values {
				out = append(out, cluster.FieldResource(c.Container, part, k))
			}
		}
		sort.Strings(out)
		return out
	}
	return nil
}

// managedBy 对象归哪个 HPA / Argo 应用管（与 takeoverOf 同一个判断）；不归它们管、或判不了归不归 HPA 管时为 nil
func managedBy(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanTakenOver {
	switch takeoverOf(snap, c) {
	case takeoverHPA:
		return &model.PlanTakenOver{Kind: model.PlanTakenByHPA, By: HPAFor(snap, c).Name}
	case takeoverArgo:
		return &model.PlanTakenOver{Kind: model.PlanTakenByArgo, By: argoOf(snap, c).App}
	case takeoverArgoUnknown:
		by := &model.PlanTakenOver{Kind: model.PlanTakenByArgoUnknown}
		if a := argoOf(snap, c); a != nil {
			by.By = a.App
		} else if w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name); w != nil {
			by.By = w.labels[cluster.ArgoInstanceLabel]
		}
		return by
	}
	return nil
}

func stampOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
