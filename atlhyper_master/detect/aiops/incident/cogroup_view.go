// atlhyper_master_v2/aiops/incident/cogroup_view.go
// 同一时刻一起出问题的一组：详情与列表里这一起属于哪一组、组里有哪些
package incident

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// coGroupOf 一组的样子；withMembers 时带上组里各起的摘要。读不到这一组时为 nil（只留日志）
func (s *Store) coGroupOf(ctx context.Context, incidentID, groupID string, rows []*database.AIOpsIncident, withMembers bool) *aiops.IncidentCoGroup {
	if len(rows) == 0 {
		return nil
	}
	kind, window := CoGroupKindOf(rows)
	g := &aiops.IncidentCoGroup{ID: groupID, Representative: incidentID == groupID, Size: len(rows),
		Kind: kind, WindowSeconds: window, Members: []aiops.IncidentLinkRef{}}
	if kind == model.CoGroupKindRelease {
		g.Release = releaseOfRows(rows)
	}
	g.Shared, g.Alike = cogroup.SharedOf(oneCauseRuleOf(rows)), true
	if cogroup.IsOneCauseRule(oneCauseRuleOf(rows)) {
		apps, troubles := brokenApps(rows)
		g.Apps, g.Alike = apps, kind != model.CoGroupKindTogether || aiops.AlikeTroubles(troubles)
	}
	g.OpenedAt = make(map[string]time.Time, len(rows))
	for _, row := range rows {
		g.OpenedAt[row.ID] = row.CreatedAt
		if StillOpen(row) {
			g.Ongoing++
		}
		if withMembers {
			g.Members = append(g.Members, refOf(toAIOpsIncident(row)))
		}
	}
	return g
}

// brokenApps 一组里真的坏了几个应用、各是哪一类毛病。从外面打不开的入口算它背后坏了的那个；跟着来的错误日志不算
func brokenApps(rows []*database.AIOpsIncident) (int, []aiops.Trouble) {
	seen := map[string]bool{}
	var troubles []aiops.Trouble
	for _, row := range rows {
		happened := aiops.ParseHappenedRecord(row.HappenedJSON)
		h := happened.Worst
		if StillOpen(row) {
			h = happened.Latest
		}
		switch {
		case aiops.IsClusterLogs(row.Subject):
		case row.DetectorTarget != "":
			if h != nil && h.Behind != nil {
				seen[aiops.AppKey(h.Behind.Subject)] = true
			}
		default:
			seen[aiops.AppKey(row.Subject)] = true
			troubles = append(troubles, aiops.TroubleOf(h))
		}
	}
	return len(seen), troubles
}

// coGroupRows 一组里的各起；读不到时为空（只留日志）
func (s *Store) coGroupRows(ctx context.Context, groupID string) []*database.AIOpsIncident {
	rows, err := s.repo.ListCoGroup(ctx, groupID)
	if err != nil {
		log.Warn("读同时发生的一组失败", "group", groupID, "err", err)
		return nil
	}
	return rows
}

// annotateCoGroups 列表里的每条事件带上它属于哪一组；grouped（折叠视图）时代表那一条再带上组里各起
func (s *Store) annotateCoGroups(ctx context.Context, rows []*database.AIOpsIncident, incidents []*aiops.Incident, grouped bool) {
	cache := map[string][]*database.AIOpsIncident{}
	for i, row := range rows {
		if row.CoGroupID == "" {
			continue
		}
		members, ok := cache[row.CoGroupID]
		if !ok {
			members = s.coGroupRows(ctx, row.CoGroupID)
			cache[row.CoGroupID] = members
		}
		incidents[i].CoGroup = s.coGroupOf(ctx, row.ID, row.CoGroupID, members, grouped && row.ID == row.CoGroupID)
	}
}

// refOf 事件的摘要（关联的另一端）
func refOf(view aiops.Incident) aiops.IncidentLinkRef {
	return aiops.IncidentLinkRef{
		IncidentID: view.ID, Subject: view.Subject, SubjectType: view.SubjectType,
		SubjectNamespace: view.SubjectNamespace, SubjectName: view.SubjectName,
		State: view.State, Severity: view.Severity, StartedAt: view.StartedAt, RootCause: view.RootCause, What: view.What, Detector: view.Detector, EndedAt: anomalyEnd(view),
		Recurrence: view.Recurrence,
	}
}

// CoGroupKindOf 一组是哪一种、窗口多长：按节点归的（规则存在库里）是节点不就绪或重启时出的事；按发布归的是同一次发布带出的；
// 检测（自带检测 / 告警条件）开的是同一时刻一起触发；其余风险状态机开的是同一组副本先后出同样的事（规则落库之前归的组也按它）
func CoGroupKindOf(rows []*database.AIOpsIncident) (string, int) {
	if rule := oneCauseRuleOf(rows); rule != "" { // 一个原因弄坏一片的，里面可能有原来归在别的组的
		return cogroup.KindOf(rule), model.TogetherWindowSeconds
	}
	for _, row := range rows {
		if cogroup.IsNodeRule(row.CoGroupRule) {
			return model.CoGroupKindNode, model.NodeGroupWindowSeconds
		}
	}
	for _, row := range rows {
		if cogroup.IsReleaseRule(row.CoGroupRule) {
			return model.CoGroupKindRelease, model.ReleaseGroupWindowSeconds
		}
	}
	for _, row := range rows {
		if row.Source != database.IncidentSourceDetector && row.Source != database.IncidentSourceCondition {
			return model.CoGroupKindReplicas, model.ReplicaGroupWindowSeconds
		}
	}
	return model.CoGroupKindSimultaneous, model.CoGroupWindowSeconds
}

// BlamedOf 库里记的「多出来的时间或失败花在哪一处」；没有、读不了为 nil
func BlamedOf(row *database.AIOpsIncident) *aiops.DependencyBlame {
	return aiops.ParseBlame(row.BlamedJSON)
}

// oneCauseRuleOf 组里存下的「一个原因弄坏一片」的规则；不是这几种为空串
func oneCauseRuleOf(rows []*database.AIOpsIncident) string {
	rules := make([]string, len(rows))
	for i, row := range rows {
		rules[i] = row.CoGroupRule
	}
	return cogroup.OneCauseRuleOf(rules)
}

// releaseOfRows 同一次发布的组是哪一次发布：组里第一条认得出的发布规则；都认不出为 nil
func releaseOfRows(rows []*database.AIOpsIncident) *aiops.SyncedRelease {
	for _, row := range rows {
		if r := cogroup.ReleaseOf(row.CoGroupRule); r != nil {
			return r
		}
	}
	return nil
}
