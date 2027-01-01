// atlhyper_master_v2/aiops/core/cogroups.go
// 同一时刻一起出问题的事件归成一组在引擎里的一环：检测开立的新事件交给归组规则（detect/aiops/cogroup），
// 组成或加入时落库并发给订阅者（通知模块据此把一组的通知合成一条）；事件关闭后不再记着；启动时从库里放回
package core

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// coGroupRestoreSince 启动时放回多久之内开立的（窗口判断最多用到两个窗口；取两种组里较长的那个窗口）
const coGroupRestoreSince = 2 * time.Duration(max(model.CoGroupWindowSeconds, model.ReplicaGroupWindowSeconds)) * time.Second

// ruleOfTransition 开立这起事件的检测（自带检测 / 告警条件）；系统自己发现的为空串
func ruleOfTransition(t aiops.IncidentTransition) string {
	switch {
	case t.Detector != nil && aiops.IsMachineDetector(t.Detector.Key):
		return "" // 几台一起停的在检测里已经合成一起；机器上的脚本、盘各是各的事
	case t.Detector != nil:
		return cogroup.RuleOf(database.IncidentSourceDetector, "", t.Detector.Key)
	case t.Condition != nil:
		return cogroup.RuleOf(database.IncidentSourceCondition, t.Condition.ID, "")
	}
	return ""
}

// trackCoGroup 每次事件变化：新开立的交给归组规则（组成或加入就落库、发给订阅者）；关闭的不再记着（组员关闭也发给订阅者）。
// 检测开的按「同一时刻同一条检测」归；状态机开的按节点（node_down.go）、同一次发布（cogroup_release.go）、
// 同一组副本先后出同样的事（cogroup_replicas.go）归
func (e *engine) trackCoGroup(ctx context.Context, t aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	if e.coGroups == nil || t.Expected != nil {
		return // 计划内的中断不与别的事件归成一组：归进去别的那几起就跟着不通知、不调查了
	}
	switch t.Kind {
	case aiops.TransitionClosed, aiops.TransitionClosedStale, aiops.TransitionNewUsual:
		e.blames.note(t.IncidentID, nil)
		if group := e.coGroups.Release(t.IncidentID); group != "" {
			e.publishCoGroup(aiops.IncidentCoGroupMember{ClusterID: t.ClusterID, IncidentID: t.IncidentID, GroupID: group, Closed: true})
		}
		return
	case aiops.TransitionCreated:
		e.oneCause.opened(t.IncidentID, t.At)
	case aiops.TransitionRecurred:
		// 节点那一起复发（又出事）：按复发的时刻重新算窗口，这一次的组员照样归到它下面
		if rule := e.nodeRuleOf(t); cogroup.AnchorOf(rule, t.SubjectKey) {
			e.observeCoGroup(ctx, t, rule, "")
		}
		return
	default:
		return
	}
	rule, workload := ruleOfTransition(t), ""
	if byNode := e.unreachableRuleOf(t); byNode != "" { // 从外面打不开、而集群底层有节点出了事：归到节点那一组
		rule = byNode
		e.incidentStore.ApplyCoGroupRule(ctx, t.IncidentID, rule)
	}
	if rule == "" {
		// 状态机开的：对象在出事的节点上按节点归（代表是节点那一起），否则开始前不久有同步带来的发布时按这次发布归，
		// 再否则按副本组；规则开立时算出、存下（重启后放回时照它判断）
		if rule = e.nodeRuleOf(t); rule == "" {
			rule, workload = e.releaseRule(ctx, t)
		}
		if rule == "" {
			rule = e.replicaRule(t, risk)
		}
		if rule != "" {
			e.incidentStore.ApplyCoGroupRule(ctx, t.IncidentID, rule)
		}
	}
	e.observeCoGroup(ctx, t, rule, workload)
	e.adoptUnreachable(ctx, t, rule)
}

// observeCoGroup 交给归组规则；组成或加入就落库、发给订阅者。workload 按发布归的服务背后的工作负载，别的为空串
func (e *engine) observeCoGroup(ctx context.Context, t aiops.IncidentTransition, rule, workload string) {
	change := e.coGroups.Observe(cogroup.Opened{IncidentID: t.IncidentID, ClusterID: t.ClusterID, Rule: rule, Subject: t.SubjectKey, OpenedAt: t.At,
		Anchor: cogroup.AnchorOf(rule, t.SubjectKey), Workload: workload})
	if change == nil {
		return
	}
	log.Info("同一时刻一起出问题的事件归成一组", "cluster", t.ClusterID, "rule", rule, "group", change.GroupID, "assigned", change.Assigned)
	e.incidentStore.ApplyCoGroup(ctx, change.GroupID, change.Assigned)
	for i, id := range change.Assigned {
		e.publishCoGroup(aiops.IncidentCoGroupMember{ClusterID: t.ClusterID, IncidentID: id, GroupID: change.GroupID, Subject: change.Subjects[i], Rule: rule})
	}
}

// SubscribeCoGroups 见 aiops.Engine
func (e *engine) SubscribeCoGroups(fn func(aiops.IncidentCoGroupMember)) {
	if fn != nil {
		e.coGroupSubscribers = append(e.coGroupSubscribers, fn)
	}
}

func (e *engine) publishCoGroup(m aiops.IncidentCoGroupMember) {
	for _, fn := range e.coGroupSubscribers {
		fn(m)
	}
}

// CoGroupHold 见 aiops.Engine
func (e *engine) CoGroupHold(incidentID string) aiops.CoGroupHold {
	if e.coGroups == nil {
		return aiops.CoGroupHold{}
	}
	h := e.coGroups.Hold(incidentID)
	if until := e.oneCause.holdOf(incidentID); h.GroupID == "" && until.After(h.Until) && until.After(e.clockNow()) {
		h.Until = until
	}
	return aiops.CoGroupHold{Until: h.Until, GroupID: h.GroupID, Representative: h.Representative, Kind: h.Kind}
}

// reloadCoGroups 启动时从库里放回近期开立的与没关闭的组员，并把没关闭的组员逐条发给订阅者
func (e *engine) reloadCoGroups() {
	if e.incidentStore == nil || e.coGroups == nil {
		return
	}
	rows := e.incidentStore.CoGroupRows(e.bgCtx, time.Now().Add(-coGroupRestoreSince))
	opened := make([]cogroup.Opened, 0, len(rows))
	members := 0
	for _, row := range rows {
		if row.IsExpected() {
			continue // 计划内的中断不归组
		}
		rule := cogroup.RuleOf(row.Source, row.ConditionID, row.DetectorKey)
		if rule == "" || cogroup.IsNodeRule(row.CoGroupRule) || cogroup.IsOneCauseRule(row.CoGroupRule) { // 检测开的、归到了别的组的，按存下的
			rule = row.CoGroupRule
		}
		if rule == "" && row.CoGroupID != "" {
			rule = cogroup.RestoredReplicaRule // 规则落库之前归的组：状态机开的事件只会归进副本组
		}
		opened = append(opened, cogroup.Opened{IncidentID: row.ID, ClusterID: row.ClusterID, Rule: rule, Subject: row.Subject,
			OpenedAt: row.CreatedAt, GroupID: row.CoGroupID, Anchor: cogroup.AnchorOf(rule, row.Subject)})
		if row.CoGroupID != "" && row.ResolvedAt == nil {
			members++
			e.publishCoGroup(aiops.IncidentCoGroupMember{ClusterID: row.ClusterID, IncidentID: row.ID, GroupID: row.CoGroupID, Subject: row.Subject, Rule: rule, Restored: true})
		}
	}
	e.coGroups.Restore(opened)
	if members > 0 {
		log.Info("同一时刻一起出问题的组已恢复", "members", members)
	}
}
