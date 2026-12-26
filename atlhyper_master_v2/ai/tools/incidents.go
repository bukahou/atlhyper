package tools

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/testtools"
)

// 事件类问题先用事件自己的事实：页面上的阶段（进行中 / 恢复观察 / 已关闭）、处理人与是否按方案恢复、调查结论与把握、方案与结果。
// 列表与详情调事件页同一个查询（带查询层补的条件名、处理人、复盘状态）；调查结论按 ai.analyze、方案按 commands.read 给（与页面同一档权限）

// 事件在页面上的阶段
const (
	phaseActive     = "active"     // 进行中（warning / incident）
	phaseRecovering = "recovering" // 恢复观察（recovery：风险已回落，观察期满才关闭）
	phaseClosed     = "closed"     // 已关闭（stable）
)

const (
	maxIncidentTimeline = 15
	maxIncidentEvidence = 5
	maxIncidentPlans    = 10
)

type recentIncidentsParams struct {
	Phase string `json:"phase,omitempty" jsonschema:"active = 进行中；recovering = 恢复观察中；closed = 已关闭；不填 = 还没关闭的（进行中 + 恢复观察）"`
	Limit int    `json:"limit,omitempty" jsonschema:"最多几起（不填为 10）"`
}

type incidentDetailParams struct {
	IncidentID string `json:"incident_id" jsonschema:"事件编号，如 inc-1737364200"`
}

func phaseOf(state aiops.EntityState) string {
	switch state {
	case aiops.StateRecovery:
		return phaseRecovering
	case aiops.StateStable, aiops.StateHealthy:
		return phaseClosed
	}
	return phaseActive
}

// recurWithinText 同一轮的门槛写成给模型看的时长（与推进事件时同一个常数）
var recurWithinText = fmt.Sprintf("%d 分钟", model.IncidentRecurWithinSeconds/60)

// riskPct 风险分写成百分制（与页面同一个写法）
func riskPct(r float64) int { return int(math.Round(r * 100)) }

// evidenceGapsFieldText 事件列表与 get_incident 里 evidenceGaps 的说明（与事件接口的同名字段同一份）
const evidenceGapsFieldText = "还没关闭的事件这一轮所依据的某一路采集断了时带 evidenceGaps（source 哪一路、state 是 reused 沿用上一份还是 not_collected 没采到、" +
	"lastSuccessAt 最后可信时间）：这一项证据不足，采集恢复前这起事件停在当前状态（不开立、不升级、不认回落、不按删除收尾），告警可能比平时晚；" +
	"不要据此说对象已经恢复或已经删除。"

// expectedFieldText 事件列表与 get_incident 里 expected 的说明（与事件接口的同名字段同一份）
const expectedFieldText = "计划内的中断带 expected（kind：rollout 发布时注定的中断 / window 维护时段 / cordon 先封锁再下线的节点，label 正在发布的工作负载名、时段名或节点名——调用人没有通知设置权限时时段名隐去、labelHidden 为真，until 到这一刻还没恢复就转成正常故障，" +
	"overdueAt 转的时刻）：overdueAt 为 null 的是事先就知道会断的，不是故障，不通知、不自动调查，也不在统计的数里；有值的按正常故障看。"

// linksFieldText get_incident 里 root / impacted / impacts 的说明（与事件详情的同名字段同一份）
const linksFieldText = "拓扑归并的关系带 root（这一起归到的源头：事件号、主体、阶段、严重度、path 从这一起沿依赖走到源头的路径、linkedAt 归过去的时刻）与 " +
	"impacted（归到这一起下面的受影响事件，每项同样的字段）：依赖图上走得到、且源头开始不晚于受影响的一起几分钟，AtlHyper 判定为受源头影响；" +
	"这是按依赖与先后的判定，不是逐条请求的证明。受影响的一起不另外自动调查，原因先看源头。" +
	"impacts 是被这一起连带、自己没开事件的对象（entityKey、kind、via 经哪个对象、edge、failedCalls 失败次数、peakErrorPct 峰值错误率、" +
	"source：caller_edge 调用方自己记的失败 / ingress_slo 入口 5xx / probe 外部探测连续失败，firstSeen / lastSeen）；它们不是事件。" +
	"impactsStatus：ok 取到过证据（impacts 为空就是没有被连带的）、no_data 没取到调用数据（不是没有）、under_root 记在源头那一起、not_recorded 没算过（改版前就结束的事件）。"

// coGroupKindText 各种组在工具说明里怎么说（每一种 model.CoGroupKinds 都要有）
var coGroupKindText = map[string]string{
	model.CoGroupKindSimultaneous: "同一条检测在几个对象上几乎同时触发（只是同时发生）",
	model.CoGroupKindReplicas:     "同一组副本先后出了同样的问题",
	model.CoGroupKindNode:         "一台节点出事（不就绪、重启，或 Pod 网络、磁盘、etcd 出了问题）时一起出的几起（代表是节点那一起）",
	model.CoGroupKindRelease:      "同一次发布带出的几起（release 是哪一次发布：同步的应用与提交号）",
}

// coGroupFieldText 两个查事件的工具里 coGroup 字段的说明（种类按 model.CoGroupKinds 逐一写）
var coGroupFieldText = func() string {
	kinds := make([]string, 0, len(model.CoGroupKinds))
	for _, k := range model.CoGroupKinds {
		kinds = append(kinds, k+" "+coGroupKindText[k])
	}
	return "归成一组的带 coGroup（id 是组编号、即代表那一起的事件号，representative 这一起是不是代表，size 组里几起，kind 组的种类，详情另给 members 各起的事件号）。" +
		"kind 的取值：" + strings.Join(kinds, "；") + "。" +
		"组不表示谁引起了谁（因果上的源头看 rootIncidentId）；一组只自动调查代表那一起，调查结论看代表的。"
}()

func recentIncidentsTool(d Deps, listLimit func(string) func(*jsonschema.Schema)) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[recentIncidentsParams]{
		Name: "get_recent_incidents",
		Description: "事件列表，与事件页同一份：每起的主体、严重度、峰值风险分（0–100）、阶段（active 进行中 / recovering 恢复观察 / closed 已关闭）、" +
			"开始与关闭时间、关闭原因（closeReason：recovered 观察期满关闭 / stale 失联关闭——主体长时间没有数据，关闭时刻不是恢复时刻，实际何时恢复不知道）、" +
			"是否已恢复（recovered：恢复观察中的与观察期满关闭的为真，失联关闭的为假）、来源（系统发现 / 告警条件，条件开的带条件名；调用人没有通知设置权限时条件名隐去，conditionHidden 为真）、处理人状态（有人认领 / 转交了、等对方接手 / 没人认领 / 按方案恢复 / 恢复了但说不清是不是方案的作用 / 自己恢复 / 没人认领而失联关闭 / 计划内的中断不需要认领 not_needed）、" +
			"有权限时带这起事件自己的调查结论（原因与把握）；" + conclusionFieldText + "counts 是进行中、恢复观察中、已关闭各几起（全部的数，不随条数上限变；与页面一样不含计划内的中断，它们各阶段几起在 expectedCounts），" +
			"total 是这次所选阶段一共几起（计划内的也列出来，所以含它们）、showing 是列出了几起，truncated 为真时还有没列出的（调大 limit 或换阶段再查）。" + notCountedText + expectedFieldText + coGroupFieldText +
			"复发过的多给 segments（共几段）、activeSeconds（累计异常秒数：各段相加，不含中间已恢复的时间，不是从开始到现在的跨度；失联关闭的不给，改给 endUnknown 为真——不知道何时结束，不要自己拿关闭时刻算时长）、" +
			"segmentStartedAt（最后一段的开始）、roundStartedAt 与 roundFirstSegment（这一轮的起点、从第几段起：" +
			"往前各段与上一段的恢复相隔不到 " + recurWithinText + " 的算同一轮）；判断什么时候开始、哪些变更在它之前，以 roundStartedAt 为准。" +
			"问「现在有几起事件、各是什么原因」时先用它，原因以事件自己的结论为准。",
		Mentions: []toolkit.Mention{
			{Tools: []string{"get_incident"}, Text: "要看一起的证据、时间线与方案用 %s。"},
			{Tools: []string{"get_incidents_overview"}, Text: "问「这周 / 最近 7 天几起」「平均多久恢复」用 %s（按自然日、与页面同一个算法），不要用这里的条数自己数。"},
		},
		Permission:  toolkit.PermAIOpsRead,
		Sensitivity: toolkit.S0Shape,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["phase"].Enum = []any{phaseActive, phaseRecovering, phaseClosed}
			listLimit("limit")(s)
		},
		Handler: func(ctx context.Context, clusterID string, p recentIncidentsParams) (string, error) {
			if d.Incidents == nil {
				return "", errNotWired("事件")
			}
			return recentIncidents(ctx, d, clusterID, p)
		},
	})
}

func recentIncidents(ctx context.Context, d Deps, clusterID string, p recentIncidentsParams) (string, error) {
	limit := orDefault(p.Limit, 10)
	query := func(opts aiops.IncidentQueryOpts, n int) ([]*aiops.Incident, int, error) {
		opts.ClusterID = clusterID
		return listIncidentsForAI(ctx, d, opts, n)
	}
	// 各阶段都数全；只有要列的阶段才取 limit 条（其余只要总数）
	take := func(phase string) int {
		if p.Phase == phase || (p.Phase == "" && phase != phaseClosed) {
			return limit
		}
		return 1
	}
	// counts 与页面同一个口径：不含现在按计划内算的，它们另在 expectedCounts；列表与 total 两种都含
	counts, expectedCounts := map[string]int{}, map[string]int{}
	var list []*aiops.Incident
	var total int
	for _, stage := range []struct {
		phase string
		opts  aiops.IncidentQueryOpts
	}{
		{phaseActive, aiops.IncidentQueryOpts{Phase: aiops.PhaseActive}},
		{phaseRecovering, aiops.IncidentQueryOpts{State: string(aiops.StateRecovery)}},
		{phaseClosed, aiops.IncidentQueryOpts{State: string(aiops.StateStable)}},
	} {
		page, all, err := query(stage.opts, take(stage.phase))
		if err != nil {
			return "", err
		}
		planned := stage.opts
		planned.Expected = aiops.ExpectedOnly
		_, plannedN, err := query(planned, 1)
		if err != nil {
			return "", err
		}
		counts[stage.phase], expectedCounts[stage.phase] = max(all-plannedN, 0), plannedN
		if p.Phase == stage.phase || (p.Phase == "" && stage.phase != phaseClosed) {
			list, total = append(list, page...), total+all
		}
	}
	if len(list) > limit {
		list = list[:limit]
	}
	conclusions := conclusionAllowed(ctx)
	conditions := conditionSpecificsAllowed(ctx)
	operators := operatorsAllowed(ctx)
	items := make([]map[string]any, 0, len(list))
	for _, inc := range list {
		if !conditions {
			inc = inc.WithoutNotifySettings()
		}
		if !operators {
			inc = inc.WithoutOperators()
		}
		item := incidentRow(inc)
		if conclusions {
			item["conclusion"] = conclusionOf(ctx, d, inc.ID)
		}
		items = append(items, item)
	}
	out := map[string]any{
		"counts": counts, "expectedCounts": expectedCounts,
		"incidents": items, "showing": len(items), "total": total,
	}
	if total > len(items) {
		out["truncated"] = true
	}
	if !conclusions {
		out["conclusionHidden"] = true
	}
	return marshal(out)
}

// incidentRow 一起事件在列表里的样子（与事件页同一份字段，风险分是百分制）。
// 条件与自带检测开的事件：峰值风险是按严重度换算的常数（riskBasis = severity），不给数，看 severity
func incidentRow(inc *aiops.Incident) map[string]any {
	basis := aiops.RiskBasisOf(inc.Source)
	row := map[string]any{
		"id": inc.ID, "subject": aiops.DescribeEntity(inc.Subject), "subjectType": inc.SubjectType,
		"severity": inc.Severity, "riskBasis": basis, "phase": phaseOf(inc.State), "state": inc.State,
		"startedAt": inc.StartedAt, "resolvedAt": inc.ResolvedAt, "source": inc.Source, "conditionName": inc.ConditionName, "conditionHidden": inc.ConditionHidden,
		"ownerStatus": inc.OwnerStatus, "planRecovery": inc.PlanRecovery, "recurrence": inc.Recurrence,
		"plansToVerify":  inc.PlansToVerify,
		"rootIncidentId": inc.RootIncidentID, "postmortemStatus": inc.PostmortemStatus,
	}
	if basis == aiops.RiskBasisEngine {
		row["peakRisk"] = riskPct(inc.PeakRisk)
	}
	// 算不算已恢复与事件页同一个判断（aiops.RecoveryOf）：失联关闭的不算，关闭时刻不是恢复时刻
	row["recovered"] = inc.Recovery().Recovered
	if inc.CloseReason != "" {
		row["closeReason"] = inc.CloseReason
	}
	if inc.Expected != nil {
		row["expected"] = inc.Expected // 计划内的中断：哪一种、叫什么、到什么时候、转成正常故障的时刻
	}
	if g := inc.CoGroup; g != nil {
		row["coGroup"] = coGroupOf(g)
	}
	if len(inc.EvidenceGaps) > 0 {
		// 这一项证据不足：哪一路（source）、沿用还是没采到（state）、最后可信时间；采集恢复前状态停在原处
		row["evidenceGaps"] = inc.EvidenceGaps
	}
	if inc.Recurrence > 0 {
		// 复发过的：共几段、最后一段的开始；这一轮的起点与从第几段起（判断「事件什么时候开始」按这一轮）
		row["segments"], row["segmentStartedAt"] = inc.Episodes, inc.LastActiveAt
		if inc.EndUnknown {
			row["endUnknown"] = true // 失联关闭：不知道何时结束，不给累计异常的数
		} else {
			row["activeSeconds"] = inc.ActiveSeconds // 累计异常（各段相加，与事件页同一个数）
		}
		row["roundStartedAt"], row["roundFirstSegment"] = inc.RoundStartedAt, inc.RoundFirstEpisode
	}
	return row
}

// coGroupOf 归成的那一组（与事件接口的 coGroup 同一份）：组编号（= 代表的事件号）、这一起是不是代表、组里几起、种类（同一次发布的带是哪一次）；
// 接口给了组里各起时带上它们的事件号
func coGroupOf(g *aiops.IncidentCoGroup) map[string]any {
	out := map[string]any{"id": g.ID, "representative": g.Representative, "size": g.Size, "kind": g.Kind}
	if g.Release != nil {
		out["release"] = g.Release
	}
	if len(g.Members) > 0 {
		ids := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			ids = append(ids, m.IncidentID)
		}
		out["members"] = ids
	}
	return out
}

func incidentDetailTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[incidentDetailParams]{
		Name: "get_incident",
		Refs: func(p incidentDetailParams) []toolkit.Ref { return incidentRef(p.IncidentID) },
		Description: fmt.Sprintf("一起事件的详情，与事件详情页同一份：阶段、严重度、峰值风险分（0–100）、开始与关闭时间、"+
			"关闭原因与是否已恢复（closeReason、recovered，与事件列表同一个写法：stale 失联关闭的不算恢复，实际何时恢复不知道）、"+
			"条件开的事件带条件名与它盯的对象（一种错误时是指纹、服务、类型、操作）、主证据与证据（最多 %d 条）、时间线（最近 %d 条）、处理人状态；"+coGroupFieldText+expectedFieldText+linksFieldText+evidenceGapsFieldText+nextStepFieldText+
			"有读调查结论的权限（与事件页的调查同一个）时带调查结论（根因、把握、证实 / 排除 / 还不确定、做过的各步、时间；之后又查了一次没查完的带 lastFailure：原因代码、时间、谁、补充说明），"+
			conclusionFieldText+"没有权限时 conclusion 为 null、conclusionHidden 为真；有权限时带方案（改了什么、谁批准、执行与结果；没结束的都在，已结束的最多 %d 个、没列的几个在 plansFinishedOmitted；"+
			"plansStatus 为 unavailable 是没读到，不是没有方案；previousPlans 是同一对象上一起事件（incidentId）留下的改动：没达标、但因为另开了这一起而没有自动改回，changeGone 为真的后来又被别处改过；"+
			"changesTarget 为假的没有改过对象，如只抓了剖析的：它的 succeeded 是抓到了，不是达标，也不是它让事件恢复的；"+
			"facts 把三件事分开写：execution 改动的指令执行没有（confirmed 有执行回执 / observed 看到新起的 Pod / current_value 没有回执、只是现值相同 / unknown / conflicting / not_executed / verified、verified_not 有人核实过），criteria 指标达标没有，recovery 事件的恢复能不能算它的作用（after_change 可以 / before_change 执行完之前就恢复了 / unclear 说不清 / not_yet 还没恢复）——不能用一件代替另一件；needsVerification 不为空的还没人核实，不能当成已经确认；"+
			"manualEdit 不为空的批准了也不会执行，要人去别处改：git 归 Argo CD 管、去 git 里改，hpa 归 HPA 管、去改它的最少 / 最多副本数）。"+
			"问某起事件的原因、现在怎么样时先用它，已经有的结论与方案不要重查一遍。",
			maxIncidentEvidence, maxIncidentTimeline, maxIncidentPlans),
		Mentions: []toolkit.Mention{
			{Tools: []string{"get_recent_incidents"}, Text: "事件编号从 %s 或上下文里取。", Otherwise: "事件编号从上下文里取。"},
			{Tools: []string{"query_errors"}, Text: "事件盯的是一种错误时再用 %s 按指纹看。"},
		},
		Permission:  toolkit.PermAIOpsRead,
		Sensitivity: toolkit.S0Shape,
		NoCluster:   true, // 按事件编号查，不用指定集群
		Handler: func(ctx context.Context, _ string, p incidentDetailParams) (string, error) {
			if d.Incidents == nil {
				return "", errNotWired("事件")
			}
			detail, err := d.Incidents.GetAIOpsIncidentDetail(ctx, p.IncidentID)
			if err != nil {
				return "", fmt.Errorf("读事件详情失败: %w", err)
			}
			// 主体在名单命名空间里的：与没有这起事件同样的回答
			if detail == nil || incidentHidden(hiddenOf(ctx), &detail.Incident) {
				return "", fmt.Errorf("%w：没有事件 %s", toolkit.ErrInvalidParams, p.IncidentID)
			}
			return marshal(incidentDetailForModel(ctx, d, detail))
		},
	})
}

// conditionSpecificsAllowed 调用人能不能看自定告警条件的名字与阈值（与事件接口同一个权限：aiops.ConditionSpecificsPermission）
func conditionSpecificsAllowed(ctx context.Context) bool {
	return toolkit.FieldAllowed(ctx, toolkit.Access{Permission: aiops.ConditionSpecificsPermission, Sensitivity: toolkit.S0Shape})
}

// operatorsAllowed 调用人能不能看「谁做的」（处理人、时间线里的操作人与留言、调查没有完成那一条的谁点的与补充说明）：
// 与事件接口同一个权限（网关的 PermOperatorsRead = commands.read）
func operatorsAllowed(ctx context.Context) bool {
	return toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermCommandsRead, Sensitivity: toolkit.S0Shape})
}

func incidentDetailForModel(ctx context.Context, d Deps, detail *aiops.IncidentDetail) map[string]any {
	if !conditionSpecificsAllowed(ctx) {
		detail = detail.WithoutNotifySettings()
	}
	if !operatorsAllowed(ctx) {
		detail = detail.WithoutOperators()
	}
	if !conclusionAllowed(ctx) {
		detail = detail.WithoutInvestigationText() // 被退回各处的原因与调查结论同一个权限
	}
	out := incidentRowWithNextStep(detail)
	content := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermTracesRead, Sensitivity: toolkit.S1Content})
	out["conditionTarget"] = d.Incidents.GetIncidentConditionTarget(ctx, &detail.Incident).ForReader(content)
	// 原因码给模型的写法（K8s 原因名原样、自己的码带说法）与给模型的原文：在副本上换，页面那一份不动
	if detail.Headline != nil {
		headline := detail.Headline.ForModel()
		out["headline"] = &headline
	} else {
		out["headline"] = detail.Headline
	}
	out["evidenceStatus"], out["impact"] = detail.EvidenceStatus, detail.Impact.ForModel()
	ev := detail.Evidence[:min(len(detail.Evidence), maxIncidentEvidence)]
	evidence := make([]aiops.IncidentEvidence, len(ev))
	for i := range ev {
		evidence[i] = ev[i].ForModel()
	}
	out["evidence"] = evidence
	tl := detail.TimelineView
	out["timeline"] = tl[max(0, len(tl)-maxIncidentTimeline):]
	out["root"], out["impacted"] = linksOf(hiddenOf(ctx), detail)
	out["impacts"], out["impactsStatus"] = affectedOf(hiddenOf(ctx), detail), detail.ImpactsStatus
	if conclusionAllowed(ctx) {
		out["conclusion"] = fullConclusionOf(ctx, d, detail.ID)
	} else {
		out["conclusion"], out["conclusionHidden"] = nil, true
	}
	if d.Plans != nil && toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermCommandsRead, Sensitivity: toolkit.S0Shape}) {
		addPlans(ctx, d, detail, out)
	}
	return out
}

// addPlans 方案几项：plansStatus 读到没有（unavailable 时 plans 也是这个状态，不是空数组）；plans 没结束的都在、已结束的最多 maxIncidentPlans 份，
// 没列的几份在 plansFinishedOmitted；previousPlans 同一对象上一起事件留下、没有自动改回的
func addPlans(ctx context.Context, d Deps, detail *aiops.IncidentDetail, out map[string]any) {
	listing, err := d.Plans.ListPlans(ctx, detail.ClusterID, detail.ID, maxIncidentPlans)
	if err != nil {
		log.Warn("读事件的方案失败，工具结果写明没读到", "incident", detail.ID, "err", err)
		out["plansStatus"], out["plans"] = plansUnavailable, map[string]any{"status": plansUnavailable}
		return
	}
	// AI 写的标题与页面同一档权限：没有 ai.analyze 时不给
	reasoning := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermAIAnalyze, Sensitivity: toolkit.S0Shape})
	row := func(pl *model.ActionPlan) map[string]any {
		title := pl.Title
		if !reasoning {
			title = ""
		}
		return map[string]any{"id": pl.ID, "title": title, "status": pl.Status, "change": pl.Change,
			// 与事件「按方案恢复」同一个判断：只抓剖析的（只读）、种类认不出的为 false
			"changesTarget": pl.Change.ChangesTarget(),
			"approvedBy":    pl.ApprovedBy, "approvedAt": pl.ApprovedAt, "steps": pl.Steps,
			// 待核实：不知道那条指令到底执行没执行，不能当成已经确认（原因 model.PlanVerify*，没有为空串）
			// 三件事分开给：指令执行没有、指标达标没有、事件的恢复能不能算它的作用（model.PlanFacts）
			"facts": pl.Facts,
			// 批准了也不会执行、要人去哪里改（model.PlanEdit*）；空串 = 批准了就会执行，或不在等批准
			"manualEdit":        pl.ManualEdit,
			"needsVerification": pl.NeedsVerification, "previousUnverified": pl.PreviousUnverified}
	}
	plans, previous := make([]map[string]any, 0, len(listing.Plans)), make([]map[string]any, 0, len(listing.Leftover))
	for _, pl := range listing.Plans {
		plans = append(plans, row(pl))
	}
	for _, pl := range listing.Leftover {
		r := row(pl)
		r["incidentId"], r["changeGone"] = pl.IncidentID, pl.ChangeGone
		previous = append(previous, r)
	}
	out["plansStatus"], out["plans"], out["plansFinishedOmitted"], out["previousPlans"] = "ok", plans, listing.FinishedOmitted, previous
}

// plansUnavailable 方案没读到（读库失败）
const plansUnavailable = "unavailable"

// affectedOf 被这一起连带、自己没开事件的对象（与事件详情的 impacts 同一份）；在测试工具名单命名空间里的去掉
func affectedOf(l testtools.List, detail *aiops.IncidentDetail) []aiops.IncidentAffected {
	out := make([]aiops.IncidentAffected, 0, len(detail.Impacts))
	for _, a := range detail.Impacts {
		if ns, _, _ := aiops.SplitEntityKey(a.EntityKey); ns == "" || !l.HasNamespace(ns) {
			out = append(out, a)
		}
	}
	return out
}

// linksOf 拓扑归并的源头与受影响事件（与事件详情的 root / impacted 同一份）；另一端的主体在测试工具名单命名空间里的去掉
func linksOf(l testtools.List, detail *aiops.IncidentDetail) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	visible := func(ref *aiops.IncidentLinkRef) bool {
		return !incidentHidden(l, &aiops.Incident{Subject: ref.Subject, SubjectNamespace: ref.SubjectNamespace})
	}
	root := detail.Root
	if root != nil && !visible(root) {
		root = nil
	}
	impacted := make([]aiops.IncidentLinkRef, 0, len(detail.Impacted))
	for i := range detail.Impacted {
		if visible(&detail.Impacted[i]) {
			impacted = append(impacted, detail.Impacted[i])
		}
	}
	return root, impacted
}
