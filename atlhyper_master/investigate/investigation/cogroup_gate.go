// atlhyper_master_v2/aiops/enricher/cogroup_gate.go
// 一起出问题的一组（detect/aiops/cogroup）：只自动调查代表那一起，其余的在时间线记一条为什么没查、调查见哪一起；
// 代表的调查上下文写明这一组，让它找共同的原因。人点的调查不经这里
package investigation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// CoGroupHolds 归组规则给的结果（aiops.Engine 满足）
type CoGroupHolds interface {
	CoGroupHold(incidentID string) aiops.CoGroupHold
}

// SetCoGroups 接上归组规则：一组只自动调查代表那一起
func (e *Enricher) SetCoGroups(h CoGroupHolds) { e.coGroups = h }

// coGroupGate 这次自动调查：要先等多久（还说不准会不会归组、代表等窗口结束；0 = 不用等），
// 以及它是不是组里不是代表的那几起（返回组编号，调用方不查并记一条；其余为空串）。
// 同一次发布的组里，代表已经不在进行、或这一起比代表更重时，这一起单独查（见 releaseMemberAlone）
func (e *Enricher) coGroupGate(evt triggerEvent) (time.Duration, string) {
	if e.coGroups == nil {
		return 0, ""
	}
	h := e.coGroups.CoGroupHold(evt.IncidentID)
	if h.GroupID != "" && !h.Representative {
		if h.Kind == model.CoGroupKindRelease && e.releaseMemberAlone(evt, h.GroupID) || oneCauseKinds[h.Kind] && e.representativeEnded(h.GroupID) {
			return 0, ""
		}
		return 0, h.GroupID
	}
	if wait := time.Until(h.Until); !h.Until.IsZero() && wait > 0 {
		return wait, ""
	}
	return 0, ""
}

// releaseMemberAlone 同一次发布的组里不是代表的这一起要不要单独自动调查：代表已经不在进行（恢复观察或已关闭），
// 或这一起这次触发时的严重度比代表的峰值更高。读不到代表时照组里的规则不查（只留日志）
func (e *Enricher) releaseMemberAlone(evt triggerEvent, groupID string) bool {
	ctx, cancel := context.WithTimeout(e.lifetime(), 10*time.Second)
	defer cancel()
	rep, err := e.incidentRepo.GetByID(ctx, groupID)
	if err != nil || rep == nil {
		log.Warn("读同一次发布的代表失败，这一起照组里的规则不自动调查", "incident", evt.IncidentID, "group", groupID, "err", err)
		return false
	}
	ended := rep.State != string(aiops.StateWarning) && rep.State != string(aiops.StateIncident)
	heavier := cogroup.ReleaseMemberHeavier(evt.Severity, rep.Severity)
	if ended || heavier {
		log.Info("同一次发布的组员单独自动调查", "incident", evt.IncidentID, "group", groupID, "representativeEnded", ended, "heavier", heavier)
		return true
	}
	return false
}

var oneCauseKinds = map[string]bool{model.CoGroupKindTogether: true, model.CoGroupKindEntry: true, model.CoGroupKindDependency: true}

// representativeEnded 代表已经好了、这一起却又出了新的变化：它没跟着好，单独查。读不到代表时照组里的规则不查（只留日志）
func (e *Enricher) representativeEnded(groupID string) bool {
	ctx, cancel := context.WithTimeout(e.lifetime(), 10*time.Second)
	defer cancel()
	rep, err := e.incidentRepo.GetByID(ctx, groupID)
	if err != nil || rep == nil {
		log.Warn("读这一件的代表失败，照组里的规则不自动调查", "group", groupID, "err", err)
		return false
	}
	return !incident.StillOpen(rep)
}

// skipGrouped 组里不是代表的这一起不自动调查：时间线记一条（调查在代表那一起、组里几起）。读不到组里几起时只少写这个数
func (e *Enricher) skipGrouped(ctx context.Context, incidentID, groupID string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	size, kind := 0, ""
	if rows, err := e.incidentRepo.ListCoGroup(ctx, groupID); err != nil {
		log.Warn("读同时发生的一组失败，时间线不写组里几起", "incident", incidentID, "group", groupID, "err", err)
	} else {
		size = len(rows)
		kind, _ = incident.CoGroupKindOf(rows)
	}
	log.Info("一组只自动调查代表那一起，这一起不查", "incident", incidentID, "group", groupID, "size", size, "kind", kind)
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: groupID, GroupSize: size, GroupKind: kind})
}

// readCoGroup 这一起所在的组（含它自己，按开立先后）；不在组里或读不到为 nil
func (e *Enricher) readCoGroup(ctx context.Context, inc *database.AIOpsIncident) (rows []*database.AIOpsIncident, failed bool) {
	if inc.CoGroupID == "" {
		return nil, false
	}
	rows, err := e.incidentRepo.ListCoGroup(ctx, inc.CoGroupID)
	if err != nil {
		log.Warn("读同时发生的一组失败，上下文写明没读到", "incident", inc.ID, "group", inc.CoGroupID, "err", err)
		return nil, true
	}
	return rows, false
}

// describeCoGroup 上下文里「归成一组的几起事件」一节（同一时刻一起触发的；同一组副本先后出同样的事见 describeReplicaGroup）：这条检测在哪几个对象上一起触发（对象与各自的检测目标）、
// 探测从哪里发出，让模型找共同的原因。不在组里为空串。⛔ 不写工具名（这一节也进后台摘要）
func describeCoGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident, platformCause string) string {
	if len(rows) < 2 {
		return ""
	}
	switch kind, _ := incident.CoGroupKindOf(rows); kind {
	case model.CoGroupKindReplicas:
		return describeReplicaGroup(inc, rows)
	case model.CoGroupKindNode:
		if platformCause != "" {
			return describePlatformGroup(inc, rows, platformCause)
		}
		return describeNodeGroup(inc, rows)
	case model.CoGroupKindRelease:
		return describeReleaseGroup(inc, rows)
	case model.CoGroupKindTogether, model.CoGroupKindEntry, model.CoGroupKindDependency:
		return describeOneCauseGroup(inc, rows, kind)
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
		fmt.Fprintf(&b, "- %s：对象 %s，检测目标 %s，%s 开立\n", row.ID, aiops.DescribeEntity(row.Subject), target, stamp(row.CreatedAt))
	}
	if inc.Source == database.IncidentSourceDetector && model.DetectorKey(inc.DetectorKey) == model.DetectorProbeUnreachable {
		b.WriteString("这些探测都是从集群里的 Station 发出、经公网访问各域名的：几个域名同时打不开，多半是它们共用的一段（集群的出口网络、DNS、入口网关或隧道、证书等）出了问题，而不是各个服务各自坏了。\n")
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

// describeReplicaGroup 「同一组副本先后出同样的事」：各起的对象与开立时刻、前后相隔多久；代表上请它把几起放在一起看
func describeReplicaGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident) string {
	var b strings.Builder
	span := rows[len(rows)-1].CreatedAt.Sub(rows[0].CreatedAt).Round(time.Minute)
	fmt.Fprintf(&b, "同一组副本先后出同样的事（同一个命名空间、同一种问题、同一个容器名）：下面 %d 起在 %s之内先后开立，归成一组：\n", len(rows), minutesText(span))
	for _, row := range rows {
		fmt.Fprintf(&b, "- %s：对象 %s，%s 开立（比第一起晚 %s）\n", row.ID, aiops.DescribeEntity(row.Subject), stamp(row.CreatedAt),
			minutesText(row.CreatedAt.Sub(rows[0].CreatedAt).Round(time.Minute)))
	}
	if inc.ID == inc.CoGroupID {
		b.WriteString("这一起是代表：这一组只自动调查这一次。请把这几起放在一起看（谁先谁后、相隔多久、在不在同一台节点、各自被结束的原因见「同命名空间同类的其他 Pod」一节），" +
			"找它们共同的原因，不要只看这一个 Pod。")
	} else {
		fmt.Fprintf(&b, "这一组的代表是 %s（自动调查在它那里）；这一次是人点的调查，同样请先看共同的原因。", inc.CoGroupID)
	}
	return b.String()
}

// describeNodeGroup 「节点不就绪或重启时出的事」：哪台节点、各起的对象与开立时刻；代表（节点那一起）上请它从节点本身找原因
func describeNodeGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident) string {
	node, rep := "", ""
	for _, row := range rows {
		if n, ok := cogroup.NodeOf(row.CoGroupRule); ok && node == "" {
			node = n
		}
		if row.ID == row.CoGroupID {
			rep = row.ID
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "节点 %s 不就绪或重启：下面 %d 起事件归成一组（节点自己那一起，与对象在这台节点上的：Pod 在这台节点上的工作负载 / Pod、端点里有这台节点上的 Pod 的 Service）：\n", node, len(rows))
	for _, row := range rows {
		fmt.Fprintf(&b, "- %s：对象 %s，%s 开立\n", row.ID, aiops.DescribeEntity(row.Subject), stamp(row.CreatedAt))
	}
	if inc.ID == inc.CoGroupID {
		b.WriteString("这一起是代表（节点自己那一起）：这一组只自动调查这一次。各对象出问题多半是因为节点不就绪或重启，请从节点本身找原因" +
			"（不就绪从什么时候到什么时候、是不是重启过见时间线；重启前后内核版本变没变按这台节点查变更），不要逐个去查各对象。")
	} else {
		fmt.Fprintf(&b, "这一组的代表是 %s（节点自己那一起，自动调查在它那里）；这一次是人点的调查，同样请先看节点本身。", rep)
	}
	return b.String()
}

// describeReleaseGroup 「同一次发布带出的几起」：哪一次发布（同步的应用与提交号）、各起的对象与开立时刻；代表上请它从这次发布找原因
func describeReleaseGroup(inc *database.AIOpsIncident, rows []*database.AIOpsIncident) string {
	release := "同一次发布"
	for _, row := range rows {
		if r := cogroup.ReleaseOf(row.CoGroupRule); r != nil {
			release = fmt.Sprintf("同一次发布（同步应用 %s，提交 %s）", r.App, r.Revision)
			break
		}
	}
	var b strings.Builder
	span := rows[len(rows)-1].CreatedAt.Sub(rows[0].CreatedAt).Round(time.Minute)
	fmt.Fprintf(&b, "%s之后，下面 %d 个工作负载在 %s之内先后出了问题，归成一组（各自在这一轮开始前不久都被这次同步发布过）：\n", release, len(rows), minutesText(span))
	for _, row := range rows {
		fmt.Fprintf(&b, "- %s：对象 %s，%s 开立\n", row.ID, aiops.DescribeEntity(row.Subject), stamp(row.CreatedAt))
	}
	if inc.ID == inc.CoGroupID {
		b.WriteString("这一起是代表：这一组只自动调查这一次。请先看这次发布改了什么（镜像、资源、环境变量、配置）、各工作负载的新版本为什么起不来或出错，" +
			"找它们共同的原因，不要只看这一个工作负载。")
	} else {
		fmt.Fprintf(&b, "这一组的代表是 %s（自动调查在它那里）；这一次单独调查这一起，同样请先看这次发布。", inc.CoGroupID)
	}
	return b.String()
}

// minutesText 「N 分钟」（不到 1 分钟写「1 分钟」）
func minutesText(d time.Duration) string {
	return fmt.Sprintf("%d 分钟", max(int(d/time.Minute), 1))
}

// groupedSkipText 时间线里「归成一组、只自动调查代表」那一条给模型的写法（按组的种类）
func groupedSkipText(skip *aiops.InvestigationSkip) string {
	if skip.GroupKind == model.CoGroupKindNode {
		return fmt.Sprintf("这一起与一台出事的节点归成一组（另外 %d 起），只自动调查节点那一起（%s）", max(skip.GroupSize-1, 0), skip.GroupIncidentID)
	}
	if skip.GroupKind == model.CoGroupKindRelease {
		return fmt.Sprintf("这一起与另外 %d 起是同一次发布带出的，归成一组，只自动调查代表那一起（%s）", max(skip.GroupSize-1, 0), skip.GroupIncidentID)
	}
	if oneCauseKinds[skip.GroupKind] {
		return fmt.Sprintf("这一起与另外 %d 起%s，合成一件，只自动调查代表那一起（%s）", max(skip.GroupSize-1, 0), map[string]string{
			model.CoGroupKindTogether: "同一分钟一起坏", model.CoGroupKindEntry: "都是从外面进来要经过的一个组件坏了带的", model.CoGroupKindDependency: "被同一个数据库或外部地址拖坏",
		}[skip.GroupKind], skip.GroupIncidentID)
	}
	if skip.GroupKind == model.CoGroupKindReplicas {
		return fmt.Sprintf("这一起与另外 %d 起是同一组副本先后出同样的事，归成一组，只自动调查代表那一起（%s）", max(skip.GroupSize-1, 0), skip.GroupIncidentID)
	}
	return fmt.Sprintf("这一起与另外 %d 起同一时刻由同一条检测触发，归成一组，只自动调查代表那一起（%s）", max(skip.GroupSize-1, 0), skip.GroupIncidentID)
}
