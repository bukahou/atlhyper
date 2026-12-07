// atlhyper_master_v2/aiops/enricher/cogroup_gate.go
// 同一时刻一起出问题的一组（aiops/cogroup）：只自动调查代表那一起，其余的在时间线记一条为什么没查、调查见哪一起；
// 代表的调查上下文写明这一组，让它找共同的原因。人点的调查不经这里
package enricher

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// CoGroupHolds 归组规则给的结果（aiops.Engine 满足）
type CoGroupHolds interface {
	CoGroupHold(incidentID string) aiops.CoGroupHold
}

// SetCoGroups 接上归组规则：一组只自动调查代表那一起
func (e *Enricher) SetCoGroups(h CoGroupHolds) { e.coGroups = h }

// coGroupGate 这次自动调查：要不要先等（还说不准会不会归组、代表等窗口结束），或直接不查（组里不是代表的，时间线记一条）
func (e *Enricher) coGroupGate(evt triggerEvent) (time.Duration, bool) {
	if e.coGroups == nil {
		return 0, false
	}
	h := e.coGroups.CoGroupHold(evt.IncidentID)
	if h.GroupID != "" && !h.Representative {
		e.skipGrouped(evt.IncidentID, h.GroupID)
		return 0, true
	}
	if wait := time.Until(h.Until); !h.Until.IsZero() && wait > 0 {
		return wait, false
	}
	return 0, false
}

// skipGrouped 组里不是代表的这一起不自动调查：时间线记一条（调查在代表那一起、组里几起）。读不到组里几起时只少写这个数
func (e *Enricher) skipGrouped(incidentID, groupID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	size := 0
	if rows, err := e.incidentRepo.ListCoGroup(ctx, groupID); err != nil {
		log.Warn("读同时发生的一组失败，时间线不写组里几起", "incident", incidentID, "group", groupID, "err", err)
	} else {
		size = len(rows)
	}
	log.Info("同一时刻一起出问题的一组只自动调查代表那一起，这一起不查", "incident", incidentID, "group", groupID, "size", size)
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: groupID, GroupSize: size})
}

// readCoGroup 这一起所在的组（含它自己，按开立先后）；不在组里或读不到为 nil
func (e *Enricher) readCoGroup(ctx context.Context, inc *database.AIOpsIncident) []*database.AIOpsIncident {
	if inc.CoGroupID == "" {
		return nil
	}
	rows, err := e.incidentRepo.ListCoGroup(ctx, inc.CoGroupID)
	if err != nil {
		log.Warn("读同时发生的一组失败，上下文里没有这一节", "incident", inc.ID, "group", inc.CoGroupID, "err", err)
		return nil
	}
	return rows
}

// describeCoGroup 上下文里「同一时刻一起触发的一组」一节：这条检测在哪几个对象上一起触发（对象与各自的检测目标）、
// 探测从哪里发出，让模型找共同的原因。不在组里为空串。⛔ 不写工具名（这一节也进后台摘要）
func describeCoGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident) string {
	if len(rows) < 2 {
		return ""
	}
	var b strings.Builder
	first := rows[0].CreatedAt
	fmt.Fprintf(&b, "同一时刻（%d 秒之内开立）%s在下面 %d 起事件的对象上一起触发，归成一组：\n",
		int(rows[len(rows)-1].CreatedAt.Sub(first)/time.Second), ruleLabel(inc), len(rows))
	for _, row := range rows {
		target := row.DetectorTarget
		if target == "" {
			target = row.Subject
		}
		fmt.Fprintf(&b, "- %s：对象 %s，检测目标 %s，%s 开立\n", row.ID, aiops.DescribeEntity(row.Subject), target, row.CreatedAt.Format("01-02 15:04:05"))
	}
	if inc.Source == database.IncidentSourceDetector && model.DetectorKey(inc.DetectorKey) == model.DetectorProbeUnreachable {
		b.WriteString("这些探测都是从集群里的 Agent 发出、经公网访问各域名的：几个域名同时打不开，多半是它们共用的一段（集群的出口网络、DNS、入口网关或隧道、证书等）出了问题，而不是各个服务各自坏了。\n")
	}
	if inc.ID == inc.CoGroupID {
		b.WriteString("这一起是代表：这一组只调查这一次，请找这几个对象共同的原因（入口路径上的共用组件见「从外面到这个入口经过的组件」一节），不要只看这一个对象。")
	} else {
		fmt.Fprintf(&b, "这一组的代表是 %s（自动调查在它那里）；这一次是人点的调查，同样请先看共同的原因。", inc.CoGroupID)
	}
	return b.String()
}

// ruleLabel 开立这一组的检测怎么叫
func ruleLabel(inc *database.AIOpsIncident) string {
	if inc.Source == database.IncidentSourceDetector {
		return "自带检测「" + model.DetectorLabel(inc.DetectorKey) + "」"
	}
	return "同一条告警条件（" + inc.ConditionID + "）"
}
