// atlhyper_master_v2/service/query/incidents_overview.go
// 事件页的汇总：都从引擎现有的读法取（事件列表与统计），不另开查询
package query

import (
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

const incidentPage = 500

// GetIncidentsOverview 事件页的汇总；loc 是看的人的时区（只在切天时用）。AIOps 没开时返回 (nil, nil)
func (q *AIOpsQuery) GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error) {
	return q.GetIncidentsOverviewExcluding(ctx, clusterID, loc, now, nil)
}

// GetIncidentsOverviewExcluding 同 GetIncidentsOverview（同一个算法），主体在 exclude 命名空间里的事件先去掉再数（给 AI 的：测试工具名单）；
// exclude 为空时与页面完全一样
func (q *AIOpsQuery) GetIncidentsOverviewExcluding(ctx context.Context, clusterID string, loc *time.Location, now time.Time, exclude []string) (*model.IncidentsOverview, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	// 最近 7 天按看的人的日历切：今天和往前 6 天。都按归并视图数：归并过的算在源头下、不单独算。
	// 计划内的中断都不算（转成正常故障的才算），另给一个起数
	today := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	weekStart := today.AddDate(0, 0, -6)
	thisWeek, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, From: weekStart, Grouped: true, Expected: aiops.ExpectedExclude, ExcludeSubjectNamespaces: exclude, Described: true})
	if err != nil {
		return nil, err
	}
	prevWeek, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, From: weekStart.AddDate(0, 0, -7), To: weekStart, Grouped: true, Expected: aiops.ExpectedExclude, ExcludeSubjectNamespaces: exclude})
	if err != nil {
		return nil, err
	}
	// 进行中的另查、不限开始时间：开始超过 7 天还没结束的也是进行中
	active, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Phase: aiops.PhaseActive, Grouped: true, Expected: aiops.ExpectedExclude, ExcludeSubjectNamespaces: exclude})
	if err != nil {
		return nil, err
	}
	// 「最后一起结束的时刻」不按归并视图：并进源头的事件可能比源头结束得晚
	ended, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, From: weekStart.AddDate(0, 0, -7), Phase: aiops.PhaseResolved, Expected: aiops.ExpectedExclude, ExcludeSubjectNamespaces: exclude})
	if err != nil {
		return nil, err
	}
	_, planned, err := q.aiopsEngine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, From: weekStart, Grouped: true, Expected: aiops.ExpectedOnly, ExcludeSubjectNamespaces: exclude, Limit: 1})
	if err != nil {
		return nil, err
	}
	stats := q.aiopsEngine.GetIncidentStats(ctx, clusterID, now.AddDate(0, 0, -30))
	out := incidentsOverview(thisWeek, prevWeek, active, ended, stats, weekStart, loc)
	out.ExpectedLast7d = planned
	causes, err := q.concludedCauses(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	withWeekSummary(out, thisWeek, causes)
	if out.WatchedSince, err = watchedWithin(ctx, q.watch, clusterID, weekStart); err != nil {
		return nil, err
	}
	return out, nil
}

// allIncidents 按页取完（事件页的汇总要全量计数，不能只数第一页）
func (q *AIOpsQuery) allIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, error) {
	var out []*aiops.Incident
	opts.Limit = incidentPage
	for {
		page, total, err := q.aiopsEngine.GetIncidents(ctx, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) == 0 || len(out) >= total {
			return out, nil
		}
		opts.Offset += len(page)
	}
}

// severeFrom 「严重 N 起」与每天的 critical 一栏数的是这一级及以上
const severeFrom = severity.High

func severe(s string) bool { return severity.Rank(s) >= severity.Rank(severeFrom) }

// ended 是最近 14 天里异常已结束的事件（不归并），只用来算最后一起结束的时刻
func incidentsOverview(thisWeek, prevWeek, active, ended []*aiops.Incident, stats *aiops.IncidentStats, weekStart time.Time, loc *time.Location) *model.IncidentsOverview {
	out := &model.IncidentsOverview{TZ: loc.String(), SevereFrom: severeFrom, Recurring: []model.SubjectCount{}, Daily: make([]model.IncidentDay, 7)}
	for i := range out.Daily {
		out.Daily[i].Day = weekStart.AddDate(0, 0, i).Format("2006-01-02")
	}
	var firstAt time.Time
	for _, inc := range thisWeek {
		out.Last7d++
		if severe(inc.Severity) {
			out.Last7dSevere++
		}
		day := inc.StartedAt.In(loc)
		i := int(time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc).Sub(weekStart).Hours()/24 + 0.5)
		if i >= 0 && i < 7 {
			if severe(inc.Severity) {
				out.Daily[i].Critical++
			} else {
				out.Daily[i].Warning++
			}
		}
	}
	out.ActiveList = []model.ActiveIncidentRef{}
	active = slices.Clone(active)
	sort.SliceStable(active, func(i, j int) bool { return active[i].StartedAt.Before(active[j].StartedAt) })
	for _, inc := range active {
		out.Active++
		if out.ActiveFirst == nil || inc.StartedAt.Before(firstAt) {
			out.ActiveFirst = &model.IncidentRefSummary{ID: inc.ID, SubjectType: inc.SubjectType, SubjectName: inc.SubjectName, Severity: inc.Severity}
			firstAt = inc.StartedAt
		}
		ref := model.ActiveIncidentRef{ID: inc.ID, SubjectType: inc.SubjectType, SubjectName: inc.SubjectName, Clearing: inc.Clearing != nil, RootIncidentID: inc.RootIncidentID}
		if inc.Root != nil {
			ref.RootSubjectName = inc.Root.SubjectName
		}
		out.ActiveList = append(out.ActiveList, ref)
	}
	out.ActiveLead = activeLead(active)

	out.LastResolvedAt = lastResolved(ended)
	out.MTTRSeconds, out.ActiveMeanSeconds, out.MTTR = meanRecovery(thisWeek)
	out.MTTRPrevWeekSeconds, out.ActiveMeanPrevWeekSeconds, out.MTTRPrevWeek = meanRecovery(prevWeek)
	if stats != nil {
		for i, rc := range stats.TopRootCauses {
			if i == 3 {
				break
			}
			ns, typ, name := aiops.SplitEntityKey(rc.EntityKey)
			out.Recurring = append(out.Recurring, model.SubjectCount{EntityKey: rc.EntityKey, Type: typ, Namespace: ns, Name: name, Count: rc.Count})
		}
	}
	return out
}

func liveState(s aiops.EntityState) bool { return s == aiops.StateWarning || s == aiops.StateIncident }

// activeLead 简报说的那一起：从开始最早的进行中事件（active 已按开始排好）出发，它归在还在进行的拓扑源头下时取源头，
// 是同组的组员而代表还在进行时取代表，否则取它自己。源头 / 代表已经恢复的不改取（说的是「现在」还在进行的）。
// active 是归并视图：源头 / 代表还在进行时组员本已折叠掉，这两步只在库里的关联与清单相差一轮时起作用
func activeLead(active []*aiops.Incident) *model.ActiveLead {
	if len(active) == 0 {
		return nil
	}
	byID := make(map[string]*aiops.Incident, len(active))
	for _, inc := range active {
		byID[inc.ID] = inc
	}
	lead, via := active[0], model.ActiveLeadViaSelf
	if r := lead.Root; r != nil && liveState(r.State) {
		if row, ok := byID[r.IncidentID]; ok {
			lead, via = row, model.ActiveLeadViaRoot
		} else {
			// 源头还在进行却不在这份清单里（它自己折叠在别处）：只有摘要，不数它下面的几起
			return &model.ActiveLead{ID: r.IncidentID, SubjectType: r.SubjectType, SubjectName: r.SubjectName, Severity: r.Severity, Via: model.ActiveLeadViaRoot}
		}
	} else if g := lead.CoGroup; g != nil && !g.Representative && g.ID != lead.ID {
		if row, ok := byID[g.ID]; ok && liveState(row.State) {
			lead, via = row, model.ActiveLeadViaCoGroup
		}
	}
	out := &model.ActiveLead{ID: lead.ID, SubjectName: lead.SubjectName, Severity: lead.Severity, Via: via, Impacted: lead.LinkedCount}
	for _, ref := range lead.Impacted {
		if liveState(ref.State) {
			out.ImpactedActive++
		}
	}
	if g := lead.CoGroup; g != nil && g.Representative && g.Size > 1 {
		out.CoGroupOthers = g.Size - 1
	}
	return out
}

// meanRecovery 已经恢复的事件（已关闭的 + 恢复观察中的，判断见 aiops.RecoveryOf）的两个平均秒数：
//   - span：首次异常到最终回落（DurationS：恢复观察中的是进入观察期时记下的，观察期满关闭的沿用它，不含观察期）
//   - active：出问题的几段相加（ActiveSeconds，列表按时间线补的，与事件页每一行同一个数）
//
// 两个数算的是同一批；还在异常中的、失联关闭的（实际何时恢复不知道）都不算，各数几起。没有已恢复的为 nil。口径一并返回
func meanRecovery(list []*aiops.Incident) (span, active *float64, basis model.RecoveryBasis) {
	basis = model.RecoveryBasis{WindowDays: 7, Measure: model.RecoveryMeasureToRecovery}
	var spanSum, activeSum float64
	for _, inc := range list {
		r := inc.Recovery()
		switch {
		case r.Lost:
			basis.Lost++
			continue
		case r.NewUsual:
			basis.NewUsual++
			continue
		case !r.Recovered:
			basis.Ongoing++
			continue
		case inc.DurationS <= 0:
			continue
		case r.Closed:
			basis.Closed++
		default:
			basis.Recovering++
		}
		spanSum += float64(inc.DurationS)
		activeSum += float64(activeOf(inc))
	}
	n := basis.Closed + basis.Recovering
	if n == 0 {
		return nil, nil, basis
	}
	s, a := math.Round(spanSum/float64(n)), math.Round(activeSum/float64(n))
	return &s, &a, basis
}

// activeOf 一起已恢复事件出问题的几段相加：列表没补上（为 0）时按 DurationS（没复发过的两者本就相同）；不超过 DurationS
func activeOf(inc *aiops.Incident) int64 {
	if inc.ActiveSeconds <= 0 {
		return inc.DurationS
	}
	return min(inc.ActiveSeconds, inc.DurationS)
}

// lastResolved 这些事件里最后一起恢复的时刻（异常结束 = 开始 + 持续；不用 ResolvedAt：那是观察期满关闭的时刻，
// 比异常结束晚一两天，拿它算「已经连续多久没事」会少算）；都没恢复时为 nil。
// 恢复观察中的事件异常已经结束（持续时长是进入观察期时记下的），同样算；还在异常中的、失联关闭的（实际何时恢复不知道）不算
func lastResolved(list []*aiops.Incident) *string {
	var last time.Time
	for _, inc := range list {
		if end := inc.Recovery().End; end.After(last) {
			last = end
		}
	}
	if last.IsZero() {
		return nil
	}
	s := last.UTC().Format(time.RFC3339)
	return &s
}
