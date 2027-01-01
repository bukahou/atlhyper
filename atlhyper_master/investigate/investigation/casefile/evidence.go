// 一次事件分析所需的全部证据：后台摘要（Complete）与深度分析（Analyze）共用一份
//
// 此前两条路径各拼各的：深度分析只有概要 / 实体 / 时间线，没有历史、OTel、Pod 状态；
// 后台分析超长截断时重建上下文又把 OTel 与 Pod 状态丢了。统一后证据只在这里组装一次。
package casefile

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/modeltime"

	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/objectstate"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// historyLookback 历史相似事件回看窗口
const historyLookback = 90 * 24 * time.Hour

// IncidentEvidence 事件分析证据（原始数据；渲染与截断在 PromptContext 里做）
type IncidentEvidence struct {
	ReadAt     time.Time // 开始取证据的时刻：之后的变化这份证据里没有
	Incident   *database.AIOpsIncident
	Entities   []*database.AIOpsIncidentEntity
	Timeline   []*database.AIOpsIncidentTimeline
	Historical []*database.AIOpsIncident
	// historyFailed 历史事件没读到（读库失败）：上下文写明没读到，⛔ 不写成「无」
	historyFailed bool
	// previous 上一次查到哪了（同一对象以前的调查，或这起事件自己早先那次）；没有为 nil
	previous *previousInvestigation
	snapshot *cluster.ClusterSnapshot // 可为 nil（无 Store 或集群离线）
	// snapshotFailed 接上了快照、但没拿到
	snapshotFailed bool

	location *time.Location // 时间写成哪个时区；nil = 不换算（UTC）

	eventsQueried bool                     // 是否注入了 event 源（未注入则上下文不出现该节）
	events        []*database.ClusterEvent // 事件窗口内的持久化 event（已排序、已限量）
	eventsFailed  bool
	// recordedEvents 事件进行期间记下的成员 K8s 事件里，上面的持久化 Warning 没有的（含 Normal；窗口内、已排序、已限量）
	recordedEvents []*database.AIOpsIncidentK8sEvent
	// recordedFailed 上面那一份没读到
	recordedFailed bool
	concurrent     []*database.AIOpsIncident // 同时段其他事件
	// concurrentMore 同时段的事件比列出来的还多；concurrentFailed 没读到
	concurrentMore, concurrentFailed bool
	// plans 挂在这起事件上的方案（谁批准、改了什么、结果）；没接上为零值（不写这一节）
	plans planEvidence
	// conditionTarget 告警条件开的事件：条件盯的对象（已按分析的权限裁好）；不是条件开的为 nil
	conditionTarget *model.ConditionTargetView
	// detector 自带检测开的事件：哪条检测、检测目标与它的探测配置；不是自带检测开的为 nil
	detector *detectorTargetView
	// entryPath 入口事件从外面到入口经过的组件；不是入口事件或没接上为 nil
	entryPath *entrypath.Path
	// coGroup 同一时刻一起出问题的那一组（含这一起，按开立先后）；不在组里为 nil
	coGroup       []*database.AIOpsIncident
	coGroupFailed bool             // 在一组里、但组里的各起没读到
	platform      platformEvidence // 集群底层：四行与组的原因（platform_context.go）
	// links 拓扑归并：归到的源头、或归到它下面的受影响事件；没有关联为 nil
	links *incidentLinks
	// resources 事件对象所在节点这段时间的资源走势、事件 Pod 的内存曲线、同类 Pod 的状态
	resources *objectstate.ResourceEvidence
	// nextStep 这起事件现在在哪一步、平台接下来按什么规则走（next_step.go）
	nextStep nextStepEvidence
	// code 挂在这起事件上的错误由后端对到代码的结果；没接上定位到代码时为 nil
	code *codeEvidence
	// lastRuns 结束过、起不来的容器最后的日志：只给初步看法读（深入调查自己会读）
	LastRuns []lastRun
}

// AssembleIncidentContext 查齐一个事件的全部证据
func (src *Sources) AssembleIncidentContext(ctx context.Context, incidentID string) (*IncidentEvidence, error) {
	readAt := time.Now()
	incident, err := src.IncidentRepo.GetByID(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("查询事件失败: %w", err)
	}
	if incident == nil {
		return nil, fmt.Errorf("事件不存在: %s", incidentID)
	}

	entities, err := src.IncidentRepo.GetEntities(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("查询受影响实体失败: %w", err)
	}
	timeline, err := src.IncidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("查询时间线失败: %w", err)
	}
	signals, signalsErr := src.IncidentRepo.GetSignals(ctx, incidentID)
	if signalsErr != nil {
		log.Warn("读事件证据失败，根因实体按库里记的写", "incident", incidentID, "err", signalsErr)
	} else {
		entities = withSourceRole(entities, incident.RootCause, signals)
	}

	ev := &IncidentEvidence{ReadAt: readAt, Incident: incident, Entities: entities, Timeline: timeline, location: src.Location}

	// 历史按主体查：Pod 重建会换名字，按领头 Pod 查会漏掉同一个工作负载的旧事件
	historyKey := incident.Subject
	if historyKey == "" {
		historyKey = incident.RootCause
	}
	if historyKey != "" {
		historical, err := src.IncidentRepo.ListByEntity(ctx, incident.ClusterID, aiops.ServiceKeyAliases(historyKey), time.Now().Add(-historyLookback))
		if err != nil {
			log.Warn("读历史事件失败，上下文写明历史没读到", "incident", incidentID, "err", err)
			ev.historyFailed = true
		}
		ev.Historical = withoutExpected(objectstate.ExcludeIncident(historical, incident.ID))
	}

	if src.Events != nil {
		from, to := eventWindow(incident, timeline, time.Now())
		ev.eventsQueried = true
		ev.events, ev.eventsFailed = collectWindowEvents(ctx, src.Events, incident.ClusterID, entities, from, to)
		ev.recordedEvents, ev.recordedFailed = src.collectRecordedEvents(ctx, incidentID, ev.events, from, to)
	}
	ev.collectConcurrent(ctx, src.IncidentRepo, RoundStart(incident, timeline))
	ev.plans = src.readPlans(ctx, incident)
	ev.nextStep = src.readNextStep(ctx, incident)

	if src.Targets != nil {
		content := src.AnalysisAllow != nil && src.AnalysisAllow(toolkit.PermTracesRead)
		ev.conditionTarget = alertcond.DescribeIncidentTarget(ctx, src.Targets, incident.Source, incident.ConditionID).ForReader(content)
	}

	ev.detector = src.readDetectorTarget(ctx, incident)
	ev.coGroup, ev.coGroupFailed = src.readCoGroup(ctx, incident)
	ev.links, ev.platform = src.readLinks(ctx, incident), src.collectPlatform(ctx, incident, ev.coGroup)

	if src.Store != nil && incident.ClusterID != "" {
		snap, err := src.Store.GetSnapshot(incident.ClusterID)
		if err != nil {
			log.Warn("读集群快照失败，上下文写明没读到", "incident", incidentID, "err", err)
		} else {
			ev.snapshot = snap
		}
		ev.snapshotFailed = ev.snapshot == nil
	}
	// 测试工具名单：成员、事件、同时段 / 同组 / 历史、快照里名单命名空间的对象去掉（之后的入口路径与资源都按去掉后的算）
	ev.hideTestTools(src.contextHidden(incident))
	ev.previous = src.readPreviousInvestigation(ctx, incident, ev.Historical)
	if src.EntryPaths != nil {
		ev.entryPath = src.EntryPaths.ForIncident(ctx, incident.ClusterID, incident.Subject, probeHostsOf(incident, ev.conditionTarget), ev.snapshot)
	}
	ev.resources = objectstate.CollectResources(ctx, objectstate.ResourceSources{IncidentRepo: src.IncidentRepo, PodSeries: src.PodSeries, NodeHistory: src.NodeHistory},
		incident, ev.Entities, timeline, ev.snapshot)
	ev.code = src.collectCode(ctx, src.incidentErrorsQuery(ev, signals, time.Now()))
	if signalsErr != nil {
		ev.code.signalsUnread() // 不知道哪些服务的错误率异常：一种都没认出来时不说成没有
	}
	return ev, nil
}

// withSubject 实体里补上事件的主体（主体是工作负载时成员里可能只有已经删掉的 Pod）
func withSubject(entities []*database.AIOpsIncidentEntity, subject string) []*database.AIOpsIncidentEntity {
	if subject == "" {
		return entities
	}
	return append(entities[:len(entities):len(entities)], &database.AIOpsIncidentEntity{EntityKey: subject})
}

// historyUnreadNote 历史事件读库失败时给模型的说明（与读到空的「无」分开）
const historyUnreadNote = "历史相似事件: 没读到（读库失败），不能据此判断此前有没有同类事件"

// PromptContext 按截断档位渲染为 LLM 上下文
func (ev *IncidentEvidence) PromptContext(level int) *prompts.IncidentPromptContext {
	lv := truncLevels[min(level, len(truncLevels)-1)]
	ev = ev.localized()

	pc := &prompts.IncidentPromptContext{
		// 异常时长与根因依赖完整的时间线与实体：截断不能让「异常持续」变成「未记录」、根因变成「未识别」
		IncidentSummary:   buildSummary(ev.Incident, ev.Timeline),
		RootCauseEntity:   buildRootCause(ev.Entities),
		AffectedEntities:  buildEntities(applyFraction(ev.Entities, lv.entities), len(ev.Entities)),
		TimelineText:      buildTimeline(newest(ev.Timeline, lv.timeline), len(ev.Timeline)),
		HistoricalContext: buildHistorical(applyFraction(ev.Historical, lv.historical), len(ev.Historical)),
	}
	if ev.historyFailed {
		pc.HistoricalContext = historyUnreadNote
	}

	if ev.eventsQueried {
		pc.K8sEvents = renderEvents(applyFraction(ev.events, lv.events), len(ev.events), ev.eventsFailed, ev.Incident.StartedAt.Location()) +
			renderRecordedEvents(applyFraction(ev.recordedEvents, lv.events), len(ev.recordedEvents), ev.Incident.StartedAt.Location())
		if ev.recordedFailed {
			pc.K8sEvents += "\n事件进行期间记下的成员 K8s 事件没读到（读库失败），不能据此说没有。"
		}
	}
	concurrent := withoutLinked(ev.concurrent, ev.links.linkedIDs()) // 已在归并关系里的不重复列
	pc.ConcurrentIncidents = buildConcurrent(ev.Incident, applyFraction(concurrent, lv.concurrent), len(concurrent), ev.concurrentMore)
	if ev.concurrentFailed {
		pc.ConcurrentIncidents = "同时段（开始前后 15 分钟）的其他事件没读到（读库失败），不能据此说没有"
	}

	pc.TimeZone = modeltime.ZoneNote(ev.location, ev.Incident.StartedAt)
	pc.ConditionTarget = describeConditionTarget(ev.conditionTarget)
	pc.DetectorTarget = describeDetectorTarget(ev.detector, ev.Incident.Subject)
	pc.EntryPath, pc.Platform = ev.entryPath.DescribeForModel(), ev.platform.describe(ev.location)
	pc.CoGroup = describeCoGroup(ev.Incident, ev.coGroup, ev.platform.groupCause)
	if ev.coGroupFailed {
		pc.CoGroup = "这起事件和别的几起归成了一组（组编号 " + ev.Incident.CoGroupID + "），但组里的各起没读到（读库失败）。"
	}
	pc.Links = strings.TrimSpace(describeBlamed(ev.Incident) + "\n" + describeLinks(ev.links, ev.location))
	pc.Plans = ev.plans.render(ev.location)
	pc.NextStep = ev.nextStep.render(ev.location)

	// 快照证据各自有条数上限，不参与截断
	if ev.snapshot != nil {
		from, _ := eventWindow(ev.Incident, ev.Timeline, time.Now())
		pc.RecentErrorTraces = buildErrorTraces(ev.snapshot, withSubject(ev.Entities, ev.Incident.Subject), from, ev.Incident.StartedAt.Location())
		pc.SLOContext = buildSLOContext(ev.snapshot.OTel, ev.Entities)
		pc.PodStates = objectstate.BuildPodStateContext(ev.snapshot, ev.Entities, objectstate.RoundOf(ev.Incident, ev.Timeline)) // A10：容器状态作为证据
		pc.PreviousRuns = objectstate.BuildPreviousRunHint(ev.snapshot, ev.Entities)
		pc.JobStates = objectstate.BuildJobStateContext(ev.snapshot, ev.Entities, ev.Incident.StartedAt.Location())
	}
	if ev.snapshotFailed {
		pc.PodStates = "没读到（拿不到集群快照）：容器、Job、链路与入口现在是什么样不知道，不能据此说正常。"
	}
	// 拿不到快照时也写（写明拿不到）
	pc.WorkloadConstraints = objectstate.BuildWorkloadConstraints(ev.snapshot, ev.Incident.Subject)
	pc.NodeResources = ev.resources.RenderNodes(ev.Incident.StartedAt.Location())
	pc.PeerPods = ev.resources.RenderPeers(ev.Incident.StartedAt.Location())
	pc.Previous, pc.PreviousRepeats = ev.previous.render(ev.Incident.StartedAt.Location()), ev.previous.repeats()
	pc.CodeLocations = ev.code.render(ev.location)
	pc.LastRunLogs = renderLastRuns(ev.LastRuns)
	return pc
}

// localized 一份时间换成显示时区的副本（只换写法，时刻不变）；库里取出来的原值不改。没设时区时按 UTC
func (ev *IncidentEvidence) localized() *IncidentEvidence {
	loc := ev.location
	out := *ev
	in := func(inc *database.AIOpsIncident) *database.AIOpsIncident {
		c := *inc
		c.StartedAt, c.CreatedAt = modeltime.In(c.StartedAt, loc), modeltime.In(c.CreatedAt, loc)
		if c.ResolvedAt != nil {
			r := modeltime.In(*c.ResolvedAt, loc)
			c.ResolvedAt = &r
		}
		return &c
	}
	list := func(src []*database.AIOpsIncident) []*database.AIOpsIncident {
		dst := make([]*database.AIOpsIncident, len(src))
		for i, inc := range src {
			dst[i] = in(inc)
		}
		return dst
	}
	out.Incident = in(ev.Incident)
	out.Historical, out.concurrent, out.coGroup = list(ev.Historical), list(ev.concurrent), list(ev.coGroup)
	out.Timeline = make([]*database.AIOpsIncidentTimeline, len(ev.Timeline))
	for i, t := range ev.Timeline {
		c := *t
		c.Timestamp = modeltime.In(c.Timestamp, loc)
		out.Timeline[i] = &c
	}
	return &out
}
