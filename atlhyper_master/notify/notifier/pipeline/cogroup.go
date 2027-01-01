// atlhyper_master_v2/notifier/pipeline/cogroup.go
// 同一时刻一起出问题的一组（detect/aiops/cogroup）：组员的告警一律不单独发（记为被组合并），组合成一条告警——
// 有组员在持续就持续（组员严重度升高照发升级），全组都结束才结束（部分恢复不发）。
// 组的那一条与别的告警走同一条路（路由、分组、反复合并、重复提醒）
package pipeline

import (
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
)

// coGroupTargetLimit 组的那一条里最多列几个对象，其余写「…」
const coGroupTargetLimit = 5

// defaultCoMemberLimit 组员表最多记几个组员（一组至少 3 个）。平时只有没关闭的组员与还没收尾的组，远到不了
const defaultCoMemberLimit = 5000

// coMemberUpdate 一条组员变化：member（组员告警的指纹）归进 group（组那一条的指纹），或这个组员的事件关闭了
type coMemberUpdate struct {
	member         string
	group          string
	representative string // 代表的事件号（调查与复盘在它那里）
	subject        string // 组员事件的主体（还没有告警的组员按它写对象）
	rule           string // 哪条检测（detector:<项> / condition:<编号>）
	// closed 组员的事件关闭了（关闭是最终的：之后不会再复发、不会再有新告警）
	closed bool
	// seq 记下的先后（到了上限时先腾出最早记下的那一组）；joinedAt 归进现在这一组的时刻
	seq      uint64
	joinedAt time.Time
	// told 归进来之前已经告诉过人：它自己说过，或原来那一组说过
	told bool
}

// applyCoMember 记下组员；它已有告警时打上组（之后读回仍不单独发），压不压住在下一轮统一判断。
// 组员关闭只做标记：这一组整个收尾后（见 pruneCoMembers）才清掉，组还在持续时个数不变
func (p *AlertPipeline) applyCoMember(u coMemberUpdate) {
	if u.closed {
		if known, ok := p.coMembers[u.member]; ok {
			known.closed = true
			p.coMembers[u.member] = known
		}
		return
	}
	u.joinedAt = p.now()
	if known, ok := p.coMembers[u.member]; ok {
		if known.group != u.group {
			p.coGroupsLeft[known.group] = true
			u.told = p.toldAs(u.member, known.group)
		} else {
			u.joinedAt, u.told = known.joinedAt, known.told
		}
		u.seq, u.closed = known.seq, known.closed
	} else {
		u.told = p.toldAs(u.member, "")
		p.makeRoomForCoMember()
		p.coMemberSeq++
		u.seq = p.coMemberSeq
	}
	p.coMembers[u.member] = u
	p.sameRule(u.group, u.rule)
	if state := p.alerts[u.member]; state != nil && state.alert.Details[alert.DetailCoGroup] != u.group {
		state.alert.Details = withDetail(state.alert.Details, alert.DetailCoGroup, u.group)
		p.persist(state)
	}
}

// makeRoomForCoMember 组员表到了上限：腾出最早记下的那一组。它的组员已有告警的，告警上记着组，照样被合并；
// 还没有告警的组员之后升级时不再认得这一组，会单独发
func (p *AlertPipeline) makeRoomForCoMember() {
	if len(p.coMembers) < p.coMemberLimit {
		return
	}
	oldest, seq := "", uint64(0)
	for _, u := range p.coMembers {
		if oldest == "" || u.seq < seq {
			oldest, seq = u.group, u.seq
		}
	}
	removed := p.dropCoGroup(oldest)
	log.Warn("同一时刻一起出问题的组员表到了上限，腾出最早记下的一组", "limit", p.coMemberLimit, "group", oldest, "members", removed)
}

// pruneCoMembers 收尾了的组从组员表里清掉：组员的事件都关闭了，组的那一条也不在了（恢复已发出，或从来没发过）
func (p *AlertPipeline) pruneCoMembers() {
	open := map[string]bool{}
	for _, u := range p.coMembers {
		if !u.closed {
			open[u.group] = true
		}
	}
	done := map[string]bool{}
	for _, u := range p.coMembers {
		if !open[u.group] && p.alerts[u.group] == nil {
			done[u.group] = true
		}
	}
	for group := range done {
		p.dropCoGroup(group)
	}
}

// dropCoGroup 组员表里去掉这一组，返回去掉了几个
func (p *AlertPipeline) dropCoGroup(group string) int {
	n := 0
	delete(p.coGroupsLeft, group)
	delete(p.oneCauseOver, group)
	for member, u := range p.coMembers {
		if u.group == group {
			delete(p.coMembers, member)
			n++
		}
	}
	return n
}

// stampCoGroup 组员的新提交带上组：替换告警内容时不丢（重启后、组员变化还没到时按库里读回的接着认）
func (p *AlertPipeline) stampCoGroup(a *alert.Alert) {
	group := ""
	if u, ok := p.coMembers[a.Fingerprint]; ok {
		group = u.group
	} else if state := p.alerts[a.Fingerprint]; state != nil {
		group = state.alert.Details[alert.DetailCoGroup]
	}
	if group != "" {
		a.Details = withDetail(a.Details, alert.DetailCoGroup, group)
	}
}

// coGroupOf 这条告警所在的组（组那一条的指纹）；不在组里为空串
func (p *AlertPipeline) coGroupOf(state *alertState) string {
	if u, ok := p.coMembers[state.alert.Fingerprint]; ok {
		return u.group
	}
	return state.alert.Details[alert.DetailCoGroup]
}

// syncCoGroups 每一轮按组员告警的状态维护组的那一条：有组员在持续 → 持续（组员变多或严重度升高时更新，升高照发升级）；
// 全组都结束 → 结束（发一条恢复）
func (p *AlertPipeline) syncCoGroups(now time.Time, timing reoccurTiming) {
	groups := map[string]*coGroupView{}
	view := func(fp string) *coGroupView {
		if groups[fp] == nil {
			groups[fp] = &coGroupView{fingerprint: fp, subjects: map[string]string{}}
		}
		return groups[fp]
	}
	for member, u := range p.coMembers {
		g := view(u.group)
		g.subjects[member] = u.subject
		g.note(u.rule)
		g.replicas = g.replicas || cogroup.IsReplicaRule(u.rule)
		if node, ok := cogroup.NodeOf(u.rule); ok {
			g.node = node
		}
		if r := cogroup.ReleaseOf(u.rule); r != nil {
			g.release = r
		}
	}
	for _, fp := range p.sortedFingerprints() {
		state := p.alerts[fp]
		if check := state.alert.Details[alert.DetailCoGroupCheck]; check != "" {
			g := view(fp) // 组的那一条（重启后组员变化还没到、组员又都已结束时，靠它收尾）
			g.note(state.alert.Details[alert.DetailCoGroupRule])
			g.replicas = g.replicas || check == alert.CoGroupCheckReplicas
			if check == alert.CoGroupCheckNode && g.node == "" {
				g.node = state.alert.Details[alert.DetailCoGroupNode]
			}
			if check == alert.CoGroupCheckRelease && g.release == nil {
				g.release = &aiops.SyncedRelease{App: state.alert.Details[alert.DetailCoGroupApp], Revision: state.alert.Details[alert.DetailCoGroupRevision]}
			}
		}
		group := state.alert.Details[alert.DetailCoGroup]
		if group == "" {
			continue
		}
		g := view(group)
		if _, ok := g.subjects[fp]; !ok {
			g.subjects[fp] = state.alert.Label(alert.LabelSubject)
		}
		if state.alert.Status == alert.StatusFiring {
			g.firing = append(g.firing, state)
		}
	}
	for _, fp := range sortedKeys(groups) {
		g := groups[fp]
		current := p.alerts[fp]
		if g.oneCause != "" && p.syncOneCause(g, current, now, timing) {
			continue
		}
		switch {
		case len(g.firing) > 0:
			next := p.coGroupAlert(g)
			if current == nil || current.alert.Status != alert.StatusFiring {
				log.Info("同一时刻一起出问题的一组：组员的通知合成一条，组员各自不发", "group", fp, "members", len(g.subjects), "firing", len(g.firing))
				p.apply(next, now, timing)
				continue
			}
			if next.Severity.Rank() > current.alert.Severity.Rank() || next.Details[alert.DetailCoGroupSize] != current.alert.Details[alert.DetailCoGroupSize] {
				p.apply(next, now, timing)
			}
		case current != nil && current.alert.Status == alert.StatusFiring:
			closing := current.alert
			closing.Status, closing.Kind, closing.EndsAt = alert.StatusResolved, alert.KindResolved, nil
			over := alert.SummaryFacts{Code: alert.SummaryGroupRecovered}
			if g.oneCause != "" {
				p.oneCauseOver[fp], closing.EndsAt = true, p.lastEnded(g)
				if closing.SummaryFacts != nil {
					over.Group = closing.SummaryFacts.Group
				}
			} else {
				closing.Details = withDetail(closing.Details, alert.DetailCoGroupSize, strconv.Itoa(len(g.subjects)))
			}
			closing.Say(over)
			if len(g.subjects) == 0 && p.coGroupsLeft[fp] { // 组员都改归到了别的组（认出是节点出的事）：不是恢复，不发
				closing.Quiet = true
				closing.Say(alert.SummaryFacts{Code: alert.SummaryGroupMoved})
			}
			p.apply(closing, now, timing)
		}
	}
}

// coGroupAlert 组的那一条：标题写哪一项检测在几个对象上同时触发，列出前几个对象；事件号是代表的（链接与送达记录指向它）；
// 严重度取持续中的组员里最高的，开始取它们里最早的；路由用的标签跟代表（或第一个组员），不带主体
func (p *AlertPipeline) coGroupAlert(g *coGroupView) alert.Alert {
	lead := g.firing[0]
	representative := strings.TrimPrefix(g.fingerprint, alert.CoGroupFingerprint(""))
	if rep := p.alerts[alert.IncidentFingerprint(representative)]; rep != nil {
		lead = rep
	}
	severity, startsAt := lead.alert.Severity, lead.alert.StartsAt
	for _, state := range g.firing {
		severity = alert.MaxSeverity(severity, state.alert.Severity)
		if state.alert.StartsAt.Before(startsAt) {
			startsAt = state.alert.StartsAt
		}
	}
	targets := p.coGroupTargets(g)
	count := len(g.subjects)
	if g.replicas && count >= model.ReplicaGroupHighAtIncidents {
		severity = alert.MaxSeverity(severity, alert.SeverityHigh) // 一台接一台出同样的事，已经不是单个副本的问题
	}
	listed := targets[:min(len(targets), coGroupTargetLimit)]
	if g.node != "" {
		if rep := p.alerts[alert.IncidentFingerprint(representative)]; rep != nil {
			g.signal, g.reason = rep.alert.Details[alert.DetailProblemSignal], rep.alert.Details[alert.DetailProblemReason]
		}
	}
	check := coGroupCheck(lead.alert, g)
	details := map[string]string{
		alert.DetailIncidentID: representative, alert.DetailCoGroupCheck: check,
		alert.DetailCoGroupSize: strconv.Itoa(count), alert.DetailCoGroupTargetKeys: strings.Join(listed, ","),
		alert.DetailCoGroupTargets: alert.GroupTargetsText(wording.Of(wording.Default), listed, len(targets)),
	}
	if g.replicas {
		details[alert.DetailProblemSignal], details[alert.DetailProblemReason] = lead.alert.Details[alert.DetailProblemSignal], lead.alert.Details[alert.DetailProblemReason]
	}
	if g.node != "" {
		details[alert.DetailCoGroupNode] = g.node
		if g.platform() {
			details[alert.DetailProblemSignal], details[alert.DetailProblemReason] = g.signal, g.reason
		}
	}
	if g.oneCause != "" {
		details[alert.DetailCoGroupRule] = g.rule
		if g.shared != nil {
			details[alert.DetailCoGroupShared], details[alert.DetailCoGroupSharedName] = g.shared.Kind, g.shared.Title()
		}
		p.describeParties(g, representative, details)
	}
	if g.release != nil {
		details[alert.DetailCoGroupApp], details[alert.DetailCoGroupRevision] = g.release.App, g.release.Revision
	}
	if name := lead.alert.Details[alert.DetailConditionName]; name != "" {
		details[alert.DetailConditionName] = name
	}
	labels := map[string]string{}
	for key, value := range lead.alert.Labels {
		if key != alert.LabelSubject {
			labels[key] = value
		}
	}
	group := alert.Alert{
		Fingerprint: g.fingerprint, Source: alert.SourceIncident, ClusterID: lead.alert.ClusterID, Severity: severity,
		Status: alert.StatusFiring, Kind: alert.KindFiring, StartsAt: startsAt, Labels: labels, Details: details,
	}
	facts := coGroupFacts(check, listed, count, g)
	if g.oneCause != "" {
		facts.At, facts.Since = p.now(), startsAt
	}
	group.Say(facts)
	return group.Named()
}
