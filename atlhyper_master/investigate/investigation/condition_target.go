package investigation

import (
	"context"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
)

// ConditionTargetDescriber 告警条件盯的对象（alertcond.Service 满足）
type ConditionTargetDescriber interface {
	DescribeTarget(ctx context.Context, conditionID string) (*model.ConditionTargetView, error)
}

// SetConditionTargets 接上告警条件：条件开的事件，调查与复盘的上下文写出条件盯的对象（一种错误时是哪一种）
func (e *Enricher) SetConditionTargets(d ConditionTargetDescriber) { e.targets = d }

// describeConditionTarget 上下文里「条件盯的是什么」一节。⛔ 不写工具名（这一节也进后台摘要，后台没有工具）
func describeConditionTarget(v *model.ConditionTargetView) string {
	switch {
	case v == nil:
		return ""
	case v.Deleted:
		return "开立这起事件的告警条件已经删除，盯的是什么已无从得知。"
	case v.Unavailable:
		return "这一次没读到开立这起事件的告警条件，盯的是什么不知道（不是没有）。"
	}
	if g := v.ErrorGroup; g != nil {
		parts := []string{"指纹 " + g.Fingerprint, "服务 " + strings.Trim(g.Namespace+"/"+g.Service, "/")}
		switch {
		case g.OperationHidden:
			parts = append(parts, "出错的是调用别人的那一段（被调的路径没有权限看）")
		case g.Operation != "" && g.Call:
			parts = append(parts, "出错的是调用别人的那一段："+g.Operation)
		case g.Operation != "":
			parts = append(parts, "操作 "+g.Operation)
		}
		if g.Type != "" {
			parts = append(parts, "类型 "+g.Type)
		}
		return fmt.Sprintf("触发这起事件的告警条件盯的是一种错误（%s）。调查先看这一种错误本身（它的次数、样例与样例的链路），"+
			"不要拿同一时段别的错误来解释；条件的读数落在这个服务上，只是为了把事件挂到工作负载上。", strings.Join(parts, "，"))
	}
	if v.Kind == model.ConditionTargetErrorGroup {
		return fmt.Sprintf("触发这起事件的告警条件盯的是一种错误（指纹 %s），库里已经没有这一种的记录。调查先按这个指纹看这一种错误本身。", v.Name)
	}
	name := strings.Trim(v.Namespace+"/"+v.Name, "/")
	if name == "" {
		name = "全部"
	}
	return fmt.Sprintf("触发这起事件的告警条件盯的是 %s %s。", v.Kind, name)
}
