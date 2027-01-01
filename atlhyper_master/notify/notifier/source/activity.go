package source

import (
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// ActivityNotice 事件处理的一步 → 说明类消息（只搬结构化字段，句子在渲染时写）。
// 路由要用的集群、严重度、主体由管道从事件的告警上取，这里不填
func ActivityNotice(activity aiops.IncidentActivity) alert.Notice {
	details := map[string]string{}
	put := func(key, value string) {
		if value != "" {
			details[key] = value
		}
	}
	put(alert.NoticeDetailActor, activity.Actor)
	put(alert.NoticeDetailTo, activity.To)
	put(alert.NoticeDetailNote, activity.Note)
	if plan := activity.Plan; plan != nil {
		put(alert.NoticeDetailPlanID, plan.ID)
		put(alert.NoticeDetailPlanTitle, plan.Title)
		put(alert.NoticeDetailPlanTarget, plan.Target)
		put(alert.NoticeDetailPlanCode, plan.Code)
		put(alert.NoticeDetailPlanChange, plan.Change)
		put(alert.NoticeDetailPlanExecution, plan.Execution)
		if r := plan.Repository; r != nil {
			put(alert.NoticeDetailRepositoryFrom, r.From)
			put(alert.NoticeDetailRepositoryTo, r.To)
		}
		if by := plan.TakenOver; by != nil {
			put(alert.NoticeDetailTakenOverKind, by.Kind)
			put(alert.NoticeDetailTakenOverBy, by.By)
		}
	}
	return alert.Notice{Kind: activity.Kind, IncidentID: activity.IncidentID, Details: details, CreatedAt: activity.At, Waiting: activity.Waiting}
}
