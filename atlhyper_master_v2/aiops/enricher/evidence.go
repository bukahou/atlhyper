// atlhyper_master_v2/aiops/enricher/evidence.go
// 一次事件分析所需的全部证据：后台摘要（Complete）与深度分析（Analyze）共用一份
//
// 此前两条路径各拼各的：深度分析只有概要 / 实体 / 时间线，没有历史、OTel、Pod 状态；
// 后台分析超长截断时重建上下文又把 OTel 与 Pod 状态丢了。统一后证据只在这里组装一次。
package enricher

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/aiops"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/entrypath"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// historyLookback 历史相似事件回看窗口
const historyLookback = 90 * 24 * time.Hour

// incidentEvidence 事件分析证据（原始数据；渲染与截断在 promptContext 里做）
type incidentEvidence struct {
	readAt     time.Time // 开始取证据的时刻：之后的变化这份证据里没有
	incident   *database.AIOpsIncident
	entities   []*database.AIOpsIncidentEntity
	timeline   []*database.AIOpsIncidentTimeline
	historical []*database.AIOpsIncident
	// historyFailed 历史事件没读到（读库失败）：上下文写明没读到，⛔ 不写成「无」
	historyFailed bool
	// previousOpen 同一对象上一起已结束事件的调查留下的「还不确定」；没有为 nil
	previousOpen *previousOpen
	snapshot     *cluster.ClusterSnapshot // 可为 nil（无 Store 或集群离线）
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
	resources *resourceEvidence
	// code 挂在这起事件上的错误由后端对到代码的结果；没接上定位到代码时为 nil
	code *codeEvidence
}

// assembleIncidentContext 查齐一个事件的全部证据
func (e *Enricher) assembleIncidentContext(ctx context.Context, incidentID string) (*incidentEvidence, error) {
	readAt := time.Now()
	incident, err := e.incidentRepo.GetByID(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("查询事件失败: %w", err)
	}
	if incident == nil {
		return nil, fmt.Errorf("事件不存在: %s", incidentID)
	}

	entities, err := e.incidentRepo.GetEntities(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("查询受影响实体失败: %w", err)
	}
	timeline, err := e.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("查询时间线失败: %w", err)
	}
	signals, signalsErr := e.incidentRepo.GetSignals(ctx, incidentID)
	if signalsErr != nil {
		log.Warn("读事件证据失败，根因实体按库里记的写", "incident", incidentID, "err", signalsErr)
	} else {
		entities = withSourceRole(entities, incident.RootCause, signals)
	}

	ev := &incidentEvidence{readAt: readAt, incident: incident, entities: entities, timeline: timeline, location: e.location}

	// 历史按主体查：Pod 重建会换名字，按领头 Pod 查会漏掉同一个工作负载的旧事件
	historyKey := incident.Subject
	if historyKey == "" {
		historyKey = incident.RootCause
	}
	if historyKey != "" {
		historical, err := e.incidentRepo.ListByEntity(ctx, incident.ClusterID, aiops.ServiceKeyAliases(historyKey), time.Now().Add(-historyLookback))
		if err != nil {
			log.Warn("读历史事件失败，上下文写明历史没读到", "incident", incidentID, "err", err)
			ev.historyFailed = true
		}
		ev.historical = withoutExpected(excludeIncident(historical, incident.ID))
	}

	if e.events != nil {
		from, to := eventWindow(incident, timeline, time.Now())
		ev.eventsQueried = true
		ev.events, ev.eventsFailed = collectWindowEvents(ctx, e.events, incident.ClusterID, entities, from, to)
		ev.recordedEvents, ev.recordedFailed = e.collectRecordedEvents(ctx, incidentID, ev.events, from, to)
	}
	ev.collectConcurrent(ctx, e.incidentRepo, roundStart(incident, timeline))
	ev.plans = e.readPlans(ctx, incident)

	if e.targets != nil {
		content := e.analysisAllow != nil && e.analysisAllow(toolkit.PermTracesRead)
		ev.conditionTarget = alertcond.DescribeIncidentTarget(ctx, e.targets, incident.Source, incident.ConditionID).ForReader(content)
	}

	ev.detector = e.readDetectorTarget(ctx, incident)
	ev.coGroup, ev.coGroupFailed = e.readCoGroup(ctx, incident)
	ev.links, ev.platform = e.readLinks(ctx, incident), e.collectPlatform(ctx, incident, ev.coGroup)

	if e.store != nil && incident.ClusterID != "" {
		snap, err := e.store.GetSnapshot(incident.ClusterID)
		if err != nil {
			log.Warn("读集群快照失败，上下文写明没读到", "incident", incidentID, "err", err)
		} else {
			ev.snapshot = snap
		}
		ev.snapshotFailed = ev.snapshot == nil
	}
	// 测试工具名单：成员、事件、同时段 / 同组 / 历史、快照里名单命名空间的对象去掉（之后的入口路径与资源都按去掉后的算）
	ev.hideTestTools(e.contextHidden(incident))
	ev.previousOpen = e.readPreviousOpen(ctx, incident, ev.historical)
	if e.entryPaths != nil {
		ev.entryPath = e.entryPaths.ForIncident(ctx, incident.ClusterID, incident.Subject, probeHostsOf(incident, ev.conditionTarget), ev.snapshot)
	}
	ev.resources = e.collectResources(ctx, incident, ev.entities, timeline, ev.snapshot)
	ev.code = e.collectCode(ctx, e.incidentErrorsQuery(ev, signals, time.Now()))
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

// truncLevel 截断档位：0 = 完整；越大删得越多。
// 顺序原则：越是直接证据越晚删 —— 同时段事件 → 历史模式 → K8s event → 时间线 → 实体
type truncLevel struct {
	concurrent, historical, events, timeline, entities fraction
}

// newest 按时间从早到晚排的一节（时间线）取最近的那一部分：缩材料时先留最近的进展
func newest[T any](s []T, f fraction) []T {
	return s[len(s)-len(applyFraction(s, f)):]
}

// fraction 保留比例
type fraction int

const (
	keepAll fraction = iota
	keepHalf
	keepFew // 最多 fewEntries 条
	keepNone
)

// fewEntries 缩到最短时时间线、实体仍各留几条：最近的进展与最要紧的对象不整节丢掉
const fewEntries = 5

// applyFraction 重要的（或最近的）排在前面的一节取前面那一部分
func applyFraction[T any](s []T, f fraction) []T {
	switch f {
	case keepHalf:
		return s[:(len(s)+1)/2]
	case keepFew:
		return s[:min(len(s), fewEntries)]
	case keepNone:
		return nil
	default:
		return s
	}
}

var truncLevels = []truncLevel{
	{keepAll, keepAll, keepAll, keepAll, keepAll},
	{keepNone, keepAll, keepAll, keepAll, keepAll},
	{keepNone, keepHalf, keepAll, keepAll, keepAll},
	{keepNone, keepNone, keepAll, keepAll, keepAll},
	{keepNone, keepNone, keepHalf, keepAll, keepAll},
	{keepNone, keepNone, keepHalf, keepHalf, keepAll},
	{keepNone, keepNone, keepHalf, keepHalf, keepHalf},
	{keepNone, keepNone, keepNone, keepFew, keepHalf},
	{keepNone, keepNone, keepNone, keepFew, keepFew},
}

// promptContext 按截断档位渲染为 LLM 上下文
func (ev *incidentEvidence) promptContext(level int) *prompts.IncidentPromptContext {
	lv := truncLevels[min(level, len(truncLevels)-1)]
	ev = ev.localized()

	pc := &prompts.IncidentPromptContext{
		// 异常时长与根因依赖完整的时间线与实体：截断不能让「异常持续」变成「未记录」、根因变成「未识别」
		IncidentSummary:   buildSummary(ev.incident, ev.timeline),
		RootCauseEntity:   buildRootCause(ev.entities),
		AffectedEntities:  buildEntities(applyFraction(ev.entities, lv.entities), len(ev.entities)),
		TimelineText:      buildTimeline(newest(ev.timeline, lv.timeline), len(ev.timeline)),
		HistoricalContext: buildHistorical(applyFraction(ev.historical, lv.historical), len(ev.historical)),
	}
	if ev.historyFailed {
		pc.HistoricalContext = historyUnreadNote
	}

	if ev.eventsQueried {
		pc.K8sEvents = renderEvents(applyFraction(ev.events, lv.events), len(ev.events), ev.eventsFailed, ev.incident.StartedAt.Location()) +
			renderRecordedEvents(applyFraction(ev.recordedEvents, lv.events), len(ev.recordedEvents), ev.incident.StartedAt.Location())
		if ev.recordedFailed {
			pc.K8sEvents += "\n事件进行期间记下的成员 K8s 事件没读到（读库失败），不能据此说没有。"
		}
	}
	concurrent := withoutLinked(ev.concurrent, ev.links.linkedIDs()) // 已在归并关系里的不重复列
	pc.ConcurrentIncidents = buildConcurrent(ev.incident, applyFraction(concurrent, lv.concurrent), len(concurrent), ev.concurrentMore)
	if ev.concurrentFailed {
		pc.ConcurrentIncidents = "同时段（开始前后 15 分钟）的其他事件没读到（读库失败），不能据此说没有"
	}

	pc.TimeZone = modeltime.ZoneNote(ev.location, ev.incident.StartedAt)
	pc.ConditionTarget = describeConditionTarget(ev.conditionTarget)
	pc.DetectorTarget = describeDetectorTarget(ev.detector, ev.incident.Subject)
	pc.EntryPath, pc.Platform = ev.entryPath.DescribeForModel(), ev.platform.describe(ev.location)
	pc.CoGroup = describeCoGroup(ev.incident, ev.coGroup, ev.platform.groupCause)
	if ev.coGroupFailed {
		pc.CoGroup = "这起事件和别的几起归成了一组（组编号 " + ev.incident.CoGroupID + "），但组里的各起没读到（读库失败）。"
	}
	pc.Links = describeLinks(ev.links, ev.location)
	pc.Plans = ev.plans.render(ev.location)

	// 快照证据各自有条数上限，不参与截断
	if ev.snapshot != nil {
		from, _ := eventWindow(ev.incident, ev.timeline, time.Now())
		pc.RecentErrorTraces = buildErrorTraces(ev.snapshot, withSubject(ev.entities, ev.incident.Subject), from, ev.incident.StartedAt.Location())
		pc.SLOContext = buildSLOContext(ev.snapshot.OTel, ev.entities)
		pc.PodStates = buildPodStateContext(ev.snapshot, ev.entities, roundOf(ev.incident, ev.timeline)) // A10：容器状态作为证据
		pc.PreviousRuns = buildPreviousRunHint(ev.snapshot, ev.entities)
		pc.JobStates = buildJobStateContext(ev.snapshot, ev.entities, ev.incident.StartedAt.Location())
	}
	if ev.snapshotFailed {
		pc.PodStates = "没读到（拿不到集群快照）：容器、Job、链路与入口现在是什么样不知道，不能据此说正常。"
	}
	// 拿不到快照时也写（写明拿不到）
	pc.WorkloadConstraints = buildWorkloadConstraints(ev.snapshot, ev.incident.Subject)
	pc.NodeResources = ev.resources.renderNodes(ev.incident.StartedAt.Location())
	pc.PeerPods = ev.resources.renderPeers(ev.incident.StartedAt.Location())
	pc.PreviousOpen = ev.previousOpen.render(ev.incident.StartedAt.Location())
	pc.CodeLocations = ev.code.render(ev.location)
	return pc
}

// localized 一份时间换成显示时区的副本（只换写法，时刻不变）；库里取出来的原值不改。没设时区时按 UTC
func (ev *incidentEvidence) localized() *incidentEvidence {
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
	out.incident = in(ev.incident)
	out.historical, out.concurrent, out.coGroup = list(ev.historical), list(ev.concurrent), list(ev.coGroup)
	out.timeline = make([]*database.AIOpsIncidentTimeline, len(ev.timeline))
	for i, t := range ev.timeline {
		c := *t
		c.Timestamp = modeltime.In(c.Timestamp, loc)
		out.timeline[i] = &c
	}
	return &out
}
