package aiops

import (
	"encoding/json"

	"AtlHyper/atlhyper_master_v2/database"
)

// 「谁做的」（处理人、时间线里的操作人、转交对象与留言）只给能看操作人的人；网关按权限决定是否裁剪

// WithoutOperators 去掉操作人的副本：处理人只留认领时间（界面写「有人在处理」）；按方案恢复只留份数。不改原对象（可能来自共享缓存）
func (inc *Incident) WithoutOperators() *Incident {
	cp := *inc
	if inc.Owner != nil {
		cp.Owner = &IncidentOwner{ClaimedAt: inc.Owner.ClaimedAt, Awaiting: inc.Owner.Awaiting, Mine: inc.Owner.Mine} // 「是不是你」不带别人的名字
	}
	if inc.PlanRecovery != nil {
		cp.PlanRecovery = &IncidentPlanRecovery{Plans: inc.PlanRecovery.Plans, ApprovedBy: []string{}, Auto: inc.PlanRecovery.Auto}
	}
	return &cp
}

// WithoutOperators 详情去掉操作人的副本：处理人同上；认领 / 转交 / 放手 / 批准方案的时间线原文与展示里的人名、留言清空；
// 调查没有完成那一条的原文去掉谁点的与补充说明
func (d *IncidentDetail) WithoutOperators() *IncidentDetail {
	cp := *d
	cp.Incident = *d.Incident.WithoutOperators()
	if d.Timeline != nil {
		cp.Timeline = make([]*IncidentTimeline, len(d.Timeline))
		for i, t := range d.Timeline {
			if t == nil {
				continue
			}
			tc := *t
			switch t.EventType {
			case TimelineClaimed, TimelineHandedOff, TimelineReleased, TimelinePlanApproved:
				tc.Detail = "" // 方案批准那一条的原文带着批准人
			case TimelineInvestigationFailed:
				tc.Detail = investigationFailedWithoutOperators(t.Detail)
			}
			cp.Timeline[i] = &tc
		}
	}
	if d.TimelineView != nil {
		cp.TimelineView = make([]IncidentTimelineItem, len(d.TimelineView))
		for i, it := range d.TimelineView {
			it.Actor, it.Target, it.Note = "", "", ""
			cp.TimelineView[i] = it
		}
	}
	return &cp
}

// WithoutInvestigationText 详情去掉调查过程里程序转述的模型内容的副本（没有读调查结论的权限时，网关与 AI 工具按
// model.InvestigationPermission 调）：调查没有完成那一条里被退回各处的原因清空（位置、栏、类别照留），原文与展示都裁。不改原对象
func (d *IncidentDetail) WithoutInvestigationText() *IncidentDetail {
	cp := *d
	if d.Timeline != nil {
		cp.Timeline = make([]*IncidentTimeline, len(d.Timeline))
		for i, t := range d.Timeline {
			if t == nil {
				continue
			}
			tc := *t
			if t.EventType == TimelineInvestigationFailed {
				tc.Detail = investigationFailedWithoutText(t.Detail)
			}
			cp.Timeline[i] = &tc
		}
	}
	if d.TimelineView != nil {
		cp.TimelineView = make([]IncidentTimelineItem, len(d.TimelineView))
		for i, it := range d.TimelineView {
			if it.Failure != nil {
				f := *it.Failure
				f.Rejections = WithoutRejectionText(f.Rejections)
				it.Failure = &f
			}
			cp.TimelineView[i] = it
		}
	}
	return &cp
}

// ForViewer 按看的人填处理人的 Mine 的副本（处理人复制一份；不改原对象）
func (inc *Incident) ForViewer(userID int64) *Incident {
	cp := *inc
	if inc.Owner != nil {
		o := *inc.Owner
		o.Mine = userID != 0 && o.UserID == userID
		cp.Owner = &o
	}
	return &cp
}

// ForViewer 详情按看的人填处理人的 Mine 的副本
func (d *IncidentDetail) ForViewer(userID int64) *IncidentDetail {
	cp := *d
	cp.Incident = *d.Incident.ForViewer(userID)
	return &cp
}

// ConditionSpecificsPermission 看自定告警条件的名字与阈值要的权限（与通知设置同一档）。
// 没有它的人只知道「这起事件是一条自定的告警条件开的」：名字、阈值与过线时的实测值都不给。
// 网关与 AI 工具都按它裁（取值与网关权限表一致，网关的测试核对）
const ConditionSpecificsPermission = "notify.manage"

// WithoutConditionSpecifics 去掉自定条件名字与阈值的副本（不改原对象）：
// 条件开的事件清空条件名、标上 ConditionHidden
func (inc *Incident) WithoutConditionSpecifics() *Incident {
	cp := *inc
	if inc.Source == database.IncidentSourceCondition {
		cp.ConditionName, cp.ConditionHidden = "", true
	}
	return &cp
}

// WithoutConditionSpecifics 详情去掉自定条件名字与阈值的副本（不改原对象）。按结构化字段认，⛔ 不看原文：
//   - 证据：信号类型是告警条件的那几行，原文（「告警条件『…』：实测 > 阈值」）清空
//   - 展示用的时间线：告警条件并入那一条清空条件名、标上 ConditionHidden（自带检测的照旧）
//   - 原始时间线：条件开的事件，「发现异常」那几条只由条件模块写（原文是条件名与阈值），清空；
//     告警条件并入那一条的 JSON 去掉条件名
func (d *IncidentDetail) WithoutConditionSpecifics() *IncidentDetail {
	cp := *d
	cp.Incident = *d.Incident.WithoutConditionSpecifics()
	if d.Evidence != nil {
		cp.Evidence = make([]IncidentEvidence, len(d.Evidence))
		for i, e := range d.Evidence {
			if e.Signal == SignalAlertCondition {
				e.Detail = ""
			}
			cp.Evidence[i] = e
		}
	}
	if d.TimelineView != nil {
		cp.TimelineView = make([]IncidentTimelineItem, len(d.TimelineView))
		for i, it := range d.TimelineView {
			if it.Kind == TimelineItemConditionMatched && it.Detector == nil {
				it.Condition, it.ConditionHidden = "", true
			}
			cp.TimelineView[i] = it
		}
	}
	if d.Timeline != nil {
		cp.Timeline = make([]*IncidentTimeline, len(d.Timeline))
		for i, t := range d.Timeline {
			if t == nil {
				continue
			}
			tc := *t
			switch {
			case t.EventType == TimelineAnomalyDetected && d.Source == database.IncidentSourceCondition:
				tc.Detail = ""
			case t.EventType == TimelineConditionMatched:
				tc.Detail = conditionMatchWithoutName(t.Detail)
			}
			cp.Timeline[i] = &tc
		}
	}
	return &cp
}

// conditionMatchWithoutName 告警条件并入那一条的 JSON 去掉条件名；读不出来的整条清空
func conditionMatchWithoutName(raw string) string {
	var m ConditionMatchDetail
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return ""
	}
	m.Condition = ""
	out, _ := json.Marshal(m) // 都是字符串字段，编码不会失败
	return string(out)
}
