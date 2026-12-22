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
	incident   *database.AIOpsIncident
	entities   []*database.AIOpsIncidentEntity
	timeline   []*database.AIOpsIncidentTimeline
	historical []*database.AIOpsIncident
	// historyFailed 历史事件没读到（读库失败）：上下文写明没读到，⛔ 不写成「无」
	historyFailed bool
	// previousOpen 同一对象上一起已结束事件的调查留下的「还不确定」；没有为 nil
	previousOpen *previousOpen
	snapshot     *cluster.ClusterSnapshot // 可为 nil（无 Store 或集群离线）

	location *time.Location // 时间写成哪个时区；nil = 不换算（UTC）

	eventsQueried bool                     // 是否注入了 event 源（未注入则上下文不出现该节）
	events        []*database.ClusterEvent // 事件窗口内的持久化 event（已排序、已限量）
	eventsFailed  bool
	// recordedEvents 事件进行期间记下的成员 K8s 事件里，上面的持久化 Warning 没有的（含 Normal；窗口内、已排序、已限量）
	recordedEvents []*database.AIOpsIncidentK8sEvent
	concurrent     []*database.AIOpsIncident // 同时段其他事件
	plans          []*model.ActionPlan       // 挂在这起事件上的方案（谁批准、改了什么、结果）
	// conditionTarget 告警条件开的事件：条件盯的对象（已按分析的权限裁好）；不是条件开的为 nil
	conditionTarget *model.ConditionTargetView
	// detector 自带检测开的事件：哪条检测、检测目标与它的探测配置；不是自带检测开的为 nil
	detector *detectorTargetView
	// entryPath 入口事件从外面到入口经过的组件；不是入口事件或没接上为 nil
	entryPath *entrypath.Path
	// coGroup 同一时刻一起出问题的那一组（含这一起，按开立先后）；不在组里为 nil
	coGroup []*database.AIOpsIncident
	// links 拓扑归并：归到的源头、或归到它下面的受影响事件；没有关联为 nil
	links *incidentLinks
	// resources 事件对象所在节点这段时间的资源走势、事件 Pod 的内存曲线、同类 Pod 的状态
	resources *resourceEvidence
	// code 挂在这起事件上的错误由后端对到代码的结果；没接上定位到代码时为 nil
	code *codeEvidence
}

// assembleIncidentContext 查齐一个事件的全部证据
func (e *Enricher) assembleIncidentContext(ctx context.Context, incidentID string) (*incidentEvidence, error) {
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

	ev := &incidentEvidence{incident: incident, entities: entities, timeline: timeline, location: e.location}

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
		ev.recordedEvents = e.collectRecordedEvents(ctx, incidentID, ev.events, from, to)
	}
	ev.concurrent = e.collectConcurrent(ctx, incident, roundStart(incident, timeline))
	if e.planSource != nil {
		plans, err := e.planSource.List(ctx, incident.ClusterID, incidentID)
		if err != nil {
			log.Warn("读事件的方案失败，上下文里没有方案", "incident", incidentID, "err", err)
		}
		ev.plans = plans
	}

	if e.targets != nil {
		content := e.analysisAllow != nil && e.analysisAllow(toolkit.PermTracesRead)
		ev.conditionTarget = alertcond.DescribeIncidentTarget(ctx, e.targets, incident.Source, incident.ConditionID).ForReader(content)
	}

	ev.detector = e.readDetectorTarget(ctx, incident)
	ev.coGroup = e.readCoGroup(ctx, incident)
	ev.links = e.readLinks(ctx, incident)

	if e.store != nil && incident.ClusterID != "" {
		if snap, err := e.store.GetSnapshot(incident.ClusterID); err == nil {
			ev.snapshot = snap
		}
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

// historyUnreadNote 历史事件读库失败时给模型的说明（与读到空的「无」分开）
const historyUnreadNote = "历史相似事件: 没读到（读库失败），不能据此判断此前有没有同类事件"

// truncLevel 截断档位：0 = 完整；越大删得越多。
// 顺序原则：越是直接证据越晚删 —— 同时段事件 → 历史模式 → K8s event → 时间线 → 实体
type truncLevel struct {
	concurrent, historical, events, timeline, entities fraction
}

// fraction 保留比例
type fraction int

const (
	keepAll fraction = iota
	keepHalf
	keepNone
)

func applyFraction[T any](s []T, f fraction) []T {
	switch f {
	case keepHalf:
		return s[:len(s)/2]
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
	{keepNone, keepNone, keepNone, keepNone, keepHalf},
	{keepNone, keepNone, keepNone, keepNone, keepNone},
}

// promptContext 按截断档位渲染为 LLM 上下文
func (ev *incidentEvidence) promptContext(level int) *prompts.IncidentPromptContext {
	lv := truncLevels[min(level, len(truncLevels)-1)]
	ev = ev.localized()

	pc := BuildIncidentContext(
		ev.incident,
		applyFraction(ev.entities, lv.entities),
		applyFraction(ev.timeline, lv.timeline),
		applyFraction(ev.historical, lv.historical),
	)
	// 异常时长依赖完整时间线：截断时间线不能让「异常持续」变成「未记录」
	pc.IncidentSummary = buildSummary(ev.incident, ev.timeline)
	if ev.historyFailed {
		pc.HistoricalContext = historyUnreadNote
	}

	if ev.eventsQueried {
		pc.K8sEvents = renderEvents(applyFraction(ev.events, lv.events), len(ev.events), ev.eventsFailed, ev.incident.StartedAt.Location()) +
			renderRecordedEvents(applyFraction(ev.recordedEvents, lv.events), len(ev.recordedEvents), ev.incident.StartedAt.Location())
	}
	concurrent := withoutLinked(ev.concurrent, ev.links.linkedIDs()) // 已在归并关系里的不重复列
	pc.ConcurrentIncidents = buildConcurrent(ev.incident, applyFraction(concurrent, lv.concurrent), len(concurrent))

	pc.TimeZone = modeltime.ZoneNote(ev.location, ev.incident.StartedAt)
	pc.ConditionTarget = describeConditionTarget(ev.conditionTarget)
	pc.DetectorTarget = describeDetectorTarget(ev.detector, ev.incident.Subject)
	pc.EntryPath = ev.entryPath.DescribeForModel()
	pc.CoGroup = describeCoGroup(ev.incident, ev.coGroup)
	pc.Links = describeLinks(ev.links, ev.location)
	pc.Plans = buildPlans(ev.plans, ev.location)

	// 快照证据各自有条数上限，不参与截断
	if ev.snapshot != nil {
		pc.RecentErrorTraces, pc.SLOContext = buildOTelContext(ev.snapshot.OTel, ev.entities, ev.incident.StartedAt.Location())
		pc.PodStates = buildPodStateContext(ev.snapshot, ev.entities, roundOf(ev.incident, ev.timeline)) // A10：容器状态作为证据
		pc.PreviousRuns = buildPreviousRunHint(ev.snapshot, ev.entities)
		pc.JobStates = buildJobStateContext(ev.snapshot, ev.entities, ev.incident.StartedAt.Location())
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
