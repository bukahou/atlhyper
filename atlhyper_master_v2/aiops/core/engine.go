// atlhyper_master_v2/aiops/core/engine.go
// AIOps 引擎核心: OnSnapshot 编排图更新 + 基线检测 + 风险评分 + 状态机评估
package core

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/baseline"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/aiops/correlator"
	"AtlHyper/atlhyper_master_v2/aiops/impact"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/aiops/k8sevents"
	"AtlHyper/atlhyper_master_v2/aiops/nodedown"
	"AtlHyper/atlhyper_master_v2/aiops/risk"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/detector"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	slocalc "AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
	"AtlHyper/model_v3/testtools"
)

var log = logger.Module("AIOps")

// engine AIOps 引擎实现（状态机的变化经 smTransitions 接进来）
type engine struct {
	store        datahub.Store
	corr         *correlator.Correlator
	stateManager *baseline.StateManager
	// legacyServices 服务实体键带上环境之前开的事件接着在旧键上走（service_key_change.go）
	legacyServices legacyServiceSubjects
	scorer         *risk.Scorer
	sm             *statemachine.StateMachine
	condClearing   aiops.ClearingSource // 可选：条件与自带检测开的事件的回落进度（SetConditionClearing）
	incidentStore  *incident.Store
	graphRepo      database.AIOpsGraphRepository
	graphSaver     *graphSnapshotSaver // Start 时创建
	riskRepo       database.AIOpsRiskHistoryRepository
	riskHistory    *riskHistoryRecorder // Start 时创建；riskRepo 为 nil 时不记
	sloRepo        database.SLORepository
	detectors      detector.Gate // 自带检测的开关；nil = 全开

	// 事件进行中累计证据的节流（同一事件每分钟最多一次）
	signalThrottle signalThrottle

	// 各集群最近一次带了 OTel 的快照：整份 OTel 没带时据它分「以前有、这一轮没采到」与「没接 OTel」
	otelSeen otelPresence

	// 事件变化的订阅者（Start 之前注册，之后只读）
	transitionSubscribers []func(aiops.IncidentTransition)

	// 拓扑归并：各集群当前有效的关联与关联变化的订阅者
	links           linkState
	linkSubscribers []func(aiops.IncidentLink)
	// external 引擎外（告警条件、自带检测）开的、还在进行的事件：归并的另一类候选（只能挂到别人下面）
	external externalActive

	// 被连带的对象：各事件已记的、取到过的证据类别；探测结果的来源（nil = 域名那一类记成没取到）；变化的订阅者
	impacts           *impact.Tracker
	probes            aiops.ProbeFailureSource
	impactSubscribers []func(aiops.IncidentAffectedUpdate)

	// 事件成员的 K8s 事件：各事件已记下的行；testTools 来源命中名单前缀的不记（与 K8s 事件落库同一份名单）
	k8sEvents *k8sevents.Tracker
	testTools testtools.List

	// 同一时刻一起出问题的一组：归组规则的内存状态与组员变化的订阅者
	coGroups           *cogroup.Tracker
	coGroupSubscribers []func(aiops.IncidentCoGroupMember)

	// 节点不就绪或重启当根因：各节点正在算的那一段；reboots 变更记录器比出来的重启（nil = 只看 Ready 条件）
	nodeDowns *nodedown.Tracker
	reboots   NodeReboots
	// expected 计划内的中断：哪几起是、判断的来源
	expected expectedIncidents
	// releases 变更记录里工作负载的发布（同一次发布带出的几起归成一组）；nil = 不按发布归组
	releases Releases

	// 异常结果缓存（供风险详情查询）
	anomalyCache map[string][]*aiops.AnomalyResult // clusterID -> anomalies
	anomalyMu    sync.RWMutex

	// 各集群上一次记下的服务实体合并（K8s Service → 链路名），变化时记一条日志
	serviceMerges serviceMergeLog

	flushInterval time.Duration
	bgCtx         context.Context
	cancel        context.CancelFunc
	// stopLoops 让定时循环停下：它们正在做的那一轮照常做完（写库用的是 bgCtx，还没取消）
	stopLoops context.CancelFunc
	wg        sync.WaitGroup

	// now 确定性检测用的时钟；nil = time.Now（测试换成模拟的时钟）
	now func() time.Time
	// retrySleep 启动恢复重试之间的等待；nil = 真等（测试换成不等的）
	retrySleep func(ctx context.Context, d time.Duration) error

	// crashes 各容器最近一次结束（近期已经结束过的「刚崩溃过」不提前结束）；nil = 不记，都按只结束过一次算
	crashes *baseline.CrashMemory
}

// clockNow 这一轮检测的时刻
func (e *engine) clockNow() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

// SubscribeTransitions 订阅事件变化（须在 Start 之前调用）
func (e *engine) SubscribeTransitions(fn func(aiops.IncidentTransition)) {
	if fn == nil {
		return
	}
	e.transitionSubscribers = append(e.transitionSubscribers, fn)
}

// publishTransition 把一次事件变化发给全部订阅者
func (e *engine) publishTransition(t aiops.IncidentTransition) {
	for _, fn := range e.transitionSubscribers {
		fn(t)
	}
}

// OnSnapshot 快照更新时触发
func (e *engine) OnSnapshot(clusterID string) {
	snap, err := e.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return
	}

	// 补上此前没写成的事件写入（写锁被占住时积压的；平时队列为空）
	if e.incidentStore != nil && e.bgCtx != nil {
		e.incidentStore.FlushPending(e.bgCtx)
	}

	// 获取 OTel 数据（直接从 snap.OTel 读取，非 Ring Buffer）
	otel := snap.OTel

	// K8s Service 名与链路里的服务名不同时，K8s Service 的实体并到链路名的实体上（规则见 ClusterSnapshot.TracedName）；
	// 没带 OTel 的快照里没有链路名，这一轮按 K8s 名。只因读了主控记下的落点才变的合并，K8s Service 原来的键上
	// 有没结束的事件时这一轮照旧（holdKnownPlacementMerges）
	names := aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNames())
	if e.sm != nil {
		names = holdKnownPlacementMerges(clusterID, snap, names, e.sm)
	}
	if otel != nil {
		e.serviceMerges.observe(clusterID, names)
	}

	// 1. 构建并更新依赖图（同时认定链路服务的评分目标，确定性信号按同一张表换过去）
	graph, targets := correlator.BuildWithTargets(clusterID, snap, otel, names, e.keepOwnServiceKeys(clusterID))
	e.corr.Update(clusterID, graph)

	// 持久化图快照（异步，不阻塞主流程；拓扑没变不写）
	if e.graphSaver != nil {
		e.graphSaver.SaveIfChanged(clusterID, graph)
	}

	// otel 已在上方从 snap.OTel 获取（直接读取，非 Ring Buffer）

	// 2. 清理已不存在于快照中的实体基线状态（防止滚动更新后旧 Pod 状态残留）。
	// 快照没带 OTel（Agent 刚启动、第一份还没查完 ClickHouse 等）时，服务、入口、日志的实体都不在活跃集合里，
	// 不能据此判定它们消失：这一轮只判 K8s 来的 Pod 与节点
	activeKeys := extractActiveEntityKeys(snap, otel, names)
	var judged func(entityKey string) bool
	if otel == nil {
		judged = isK8sOnlyEntity
	}
	if removed := e.stateManager.CleanupStaleEntities(clusterID, activeKeys, judged); removed > 0 {
		log.Debug("清理过期基线状态", "cluster", clusterID, "removed", removed)
	}

	// 3. 提取指标并进行基线检测（路径 A: EMA+3σ）
	points := baseline.ExtractMetrics(clusterID, snap, otel)
	if len(points) == 0 {
		return
	}

	results := e.stateManager.UpdateAt(clusterID, points, e.clockNow())
	keepOpen := e.openIncidentEntities(clusterID, snap)
	if !e.detectorOn(model.DetectorBaseline) {
		results = quietBaselineAnomalies(results, keepOpen)
	}

	// 路径 B: 确定性异常直注（绕过冷启动）
	detectAt := e.clockNow()
	repeats := e.crashes.Observe(clusterID, snap, detectAt)
	deterministicResults := baseline.ExtractDeterministicAnomaliesAt(snap, detectAt, repeats)
	if !e.detectorOn(model.DetectorContainer) {
		deterministicResults = withoutMetric(deterministicResults, containerAnomalyMetric, keepOpen)
	}
	if !e.detectorOn(model.DetectorJobFailed) {
		deterministicResults = withoutMetric(deterministicResults, baseline.JobFailedMetric, keepOpen)
	}
	// Enhanced: OTel 确定性异常（APM 高错误率/高延迟、日志错误尖峰）
	// otel==nil 时函数内部直接 return nil，不影响 Basic 层
	otelDeterministic := baseline.ExtractOTelDeterministicAnomalies(otel)
	// 链路里另一个名字的服务信号换到它归属的实体上；换过的这一轮状态机按原来的服务键过滤后重新取同一指标的最高分（roundEvidence）
	var rerank []*aiops.AnomalyResult
	if routeServiceSignals(targets, otelDeterministic) > 0 {
		rerank = otelDeterministic
	}
	deterministicResults = append(deterministicResults, otelDeterministic...)
	results = mergeAnomalyResults(results, deterministicResults)
	// 正在被删除的 Pod：没就绪 / 不在运行的原因写成正在被删除（异常照报）
	baseline.MarkPodDeletion(results, snap)

	// 缓存异常结果
	e.anomalyMu.Lock()
	e.anomalyCache[clusterID] = results
	e.anomalyMu.Unlock()

	if len(results) > 0 {
		anomalyCount := 0
		for _, r := range results {
			if r.IsAnomaly {
				anomalyCount++
			}
		}
		if anomalyCount > 0 {
			log.Debug("检测到异常", "cluster", clusterID, "anomalies", anomalyCount)
		}

		// 3. 风险评分
		clusterRisk := e.scorer.Calculate(clusterID, graph, results, e.buildSLOContext(clusterID))
		if clusterRisk != nil {
			log.Debug("集群风险评分", "cluster", clusterID,
				"risk", clusterRisk.Risk, "level", clusterRisk.Level,
				"anomalies", clusterRisk.AnomalyCount)
			if e.riskHistory != nil {
				e.riskHistory.Observe(clusterID, clusterRisk.Risk, e.clockNow())
			}
		}

		// 4. 状态机评估（以主体为单位）；出事的节点直接给风险（不经评分，免得传给节点上所有的 Pod）
		if e.sm != nil {
			ev := e.roundEvidence(clusterID, snap, graph, results, rerank)
			e.evaluateSubjects(clusterID, snap, e.scorer.GetEntityRiskMap(clusterID), ev, e.observeNodeDowns(clusterID, snap, e.clockNow()))
		}
	}
}

// evaluateSubjects 把实体风险按主体聚合后交给状态机。
// 风险计算、基线、依赖图仍以实体为单位；只有状态机与事件以主体为单位。
// ev 是这一轮各路的采集情况与只按新证据算的实体风险（nil = 全部是新的），挂在各主体上交给状态机
func (e *engine) evaluateSubjects(
	clusterID string,
	snap *cluster.ClusterSnapshot,
	entityRisks map[string]*aiops.EntityRisk,
	ev *roundEvidence,
	downs []nodedown.Episode,
) {
	subjects := subject.ResolveSubjects(snap)
	relearning := e.legacyServices.alias(clusterID, entityRisks, subjects, e.sm, e.stateManager, e.clockNow())
	subjectRisks := subject.AggregateBySubject(entityRisks, subjects)
	ev.attach(subjectRisks, subjects)
	attachServing(subjectRisks, snap)
	markRelearning(subjectRisks, relearning)
	overlayNodeDowns(subjectRisks, snap, downs)
	e.sm.EvaluateWithAbsence(e.bgCtx, clusterID, subjectRisks, ev.absenceCheck())
	e.reviewExpectedDetected(clusterID, subjectRisks)
	now := e.clockNow()
	e.recordActiveSignals(clusterID, subjectRisks, now)
	round := e.updateLinks(clusterID, subjects, now)
	e.updateImpacts(clusterID, snap, round, now)
	e.recordK8sEvents(clusterID, snap, round, now)
}

// ==================== 事件变化 ====================

// smTransitions 状态机的变化接进引擎（statemachine.TransitionHandler）：当下只改计划内事件的登记，落库与发出在状态机放开锁之后
type smTransitions struct{ *engine }

// NoteTransition 拿着状态机里这个集群的锁时调：只改内存里的登记、给变化带上计划内的标记
func (t smTransitions) NoteTransition(transition *aiops.IncidentTransition) {
	t.trackExpected(transition)
}

// OnTransition 出锁之后调，同一个集群一条做完再来下一条
func (t smTransitions) OnTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	t.applyTransition(ctx, transition, risk)
}

// OnTransition 一次事件变化从头到尾：登记计划内的标记，再落库、发给订阅者（引擎外开的事件走这里）
func (e *engine) OnTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	e.trackExpected(&transition)
	e.applyTransition(ctx, transition, risk)
}

// applyTransition 先落库，再发给订阅者。
// 顺序不能反：订阅者（AI 后台分析、复盘、通知）拿到变化后会回头读这条事件。写库进了重试队列（存储卡住）时，
// 这次变化排在这些写入后面，写成之后才发；各次变化按发生的先后发出
func (e *engine) applyTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	e.incidentStore.ApplyTransition(ctx, transition, risk)
	e.recordRecovery(ctx, transition)
	if transition.Kind == aiops.TransitionSeverityCapped {
		return // 只记时间线：状态、严重度都没变，不归组、不发给订阅者（通知、调查、复盘）
	}
	e.trackCoGroup(ctx, transition, risk) // 建事件那一行落库之后再记组，组员变化先于这次变化发给订阅者
	if transition.Problem == nil {
		transition.Problem = incident.ProblemOf(risk) // 通知标题写「什么问题」：与事件页的主证据同一个判断
	}
	if (transition.Kind == aiops.TransitionCreated || transition.Kind == aiops.TransitionExpectedOverdue) && risk != nil {
		transition.WeakOpening = risk.OnlyOneWeakSignal()
	}
	e.incidentStore.AfterPendingWrites(ctx, "发出事件变化 "+string(transition.Kind)+" "+transition.IncidentID, func() {
		e.publishTransition(transition)
	})
}

// RecordExternalTransition 见 aiops.Engine：与状态机的变化走同一条路（先落库，再发给订阅者）
func (e *engine) RecordExternalTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	e.OnTransition(ctx, transition, risk)
	e.external.observe(transition)
}

// ==================== 查询方法 ====================

// GetGraph 获取指定集群的依赖图
func (e *engine) GetGraph(clusterID string) *aiops.DependencyGraph {
	return e.corr.GetGraph(clusterID)
}

// GetGraphTrace 追踪指定实体的上下游链路
func (e *engine) GetGraphTrace(clusterID, fromKey, direction string, maxDepth int) *aiops.TraceResult {
	return e.corr.Trace(clusterID, fromKey, direction, maxDepth)
}

// GetBaseline 获取指定实体的基线状态
func (e *engine) GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline {
	return e.stateManager.GetStates(clusterID, entityKey)
}

// GetClusterRisk 获取集群风险评分
func (e *engine) GetClusterRisk(clusterID string) *aiops.ClusterRisk {
	return e.scorer.GetClusterRisk(clusterID)
}

// GetEntityRisks 获取实体风险列表
func (e *engine) GetEntityRisks(clusterID, sortBy string, limit int) []*aiops.EntityRisk {
	return e.scorer.GetEntityRisks(clusterID, sortBy, limit)
}

// GetEntityRisk 获取单个实体的风险详情
func (e *engine) GetEntityRisk(clusterID, entityKey string) *aiops.EntityRiskDetail {
	entityRisk := e.scorer.GetEntityRisk(clusterID, entityKey)
	if entityRisk == nil {
		return nil
	}

	// 获取该实体的异常指标
	var metrics []*aiops.AnomalyResult
	e.anomalyMu.RLock()
	for _, a := range e.anomalyCache[clusterID] {
		if a.EntityKey == entityKey {
			metrics = append(metrics, a)
		}
	}
	e.anomalyMu.RUnlock()

	// 获取传播路径
	propagation := e.scorer.GetPropagationPaths(clusterID, entityKey)

	// 构建因果树：以查询实体为中心，BFS 依赖图，收集关联异常实体
	causalTree := e.buildCausalTree(clusterID, entityKey)

	return &aiops.EntityRiskDetail{
		EntityRisk:  *entityRisk,
		Metrics:     metrics,
		Propagation: propagation,
		CausalTree:  causalTree,
	}
}

// buildCausalTree 以查询实体为中心，利用依赖图构建因果树
// 上游：谁指向我（reverse adjacency），下游：我指向谁（adjacency）
// 总深度 ≤ 2（邻居 + 邻居的邻居），仅包含有异常指标的实体
func (e *engine) buildCausalTree(clusterID, entityKey string) []*aiops.CausalTreeNode {
	graph := e.corr.GetGraph(clusterID)
	if graph == nil {
		return nil
	}

	// 构建实体 → 异常指标索引
	anomalyIndex := make(map[string][]*aiops.AnomalyResult)
	e.anomalyMu.RLock()
	for _, a := range e.anomalyCache[clusterID] {
		if a.IsAnomaly {
			anomalyIndex[a.EntityKey] = append(anomalyIndex[a.EntityKey], a)
		}
	}
	e.anomalyMu.RUnlock()

	// 获取边类型索引：from|to → edgeType（只取在用的边，与下面的邻接表一致）
	edgeTypeIndex := make(map[string]string)
	for _, edge := range graph.Edges {
		if edge.InUse() {
			edgeTypeIndex[edge.From+"|"+edge.To] = edge.Type
		}
	}

	entityRiskMap := e.scorer.GetEntityRiskMap(clusterID)

	// 辅助函数：为邻居创建节点
	buildNode := func(neighborKey, edgeType, direction string, depth int) *aiops.CausalTreeNode {
		metrics := anomalyIndex[neighborKey]
		if len(metrics) == 0 && depth > 0 {
			return nil // 非直接邻居且无异常则跳过
		}

		node := &aiops.CausalTreeNode{
			EntityKey:  neighborKey,
			EntityType: aiops.ExtractEntityType(neighborKey),
			EdgeType:   edgeType,
			Direction:  direction,
			Metrics:    metrics,
		}
		if r := entityRiskMap[neighborKey]; r != nil {
			node.RFinal = r.RFinal
		}
		return node
	}

	// 两个方向各自的邻居（去重、按键排好）：上游 = 谁指向它，下游 = 它指向谁
	type direction struct {
		name      string
		neighbors map[string][]string
		edgeKey   func(near, far string) string // near 与更远一层 far 之间那条边在 edgeTypeIndex 里的键
	}
	dirs := []direction{
		{"upstream", graph.Reverse(), func(near, far string) string { return far + "|" + near }},
		{"downstream", graph.Adjacency(), func(near, far string) string { return near + "|" + far }},
	}
	neighborsOf := func(index map[string][]string, key string) []string {
		out := slices.Clone(index[key])
		slices.Sort(out)
		return slices.Compact(out)
	}
	// 先登记两个方向的全部直连（直连的不再出现在第二层；互相调用的对方上下游各列一次），再扩第二层
	shown := map[string]bool{entityKey: true}
	for _, d := range dirs {
		for _, k := range neighborsOf(d.neighbors, entityKey) {
			shown[k] = true
		}
	}

	var result []*aiops.CausalTreeNode
	for _, d := range dirs {
		second := map[string]bool{}
		for _, near := range neighborsOf(d.neighbors, entityKey) {
			if near == entityKey {
				continue
			}
			node := buildNode(near, edgeTypeIndex[d.edgeKey(entityKey, near)], d.name, 0)
			if node == nil {
				continue
			}
			for _, far := range neighborsOf(d.neighbors, near) {
				if shown[far] || second[far] {
					continue
				}
				second[far] = true
				if child := buildNode(far, edgeTypeIndex[d.edgeKey(near, far)], d.name, 1); child != nil {
					node.Children = append(node.Children, child)
				}
			}
			result = append(result, node)
		}
	}

	return result
}

// GetIncidents 查询事件列表
func (e *engine) GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	list, total, err := e.incidentStore.GetIncidents(ctx, opts)
	if err == nil {
		withClearing(e.clearing(), list, e.clockNow())
		withEvidenceGaps(e.sm, list)
	}
	return list, total, err
}

// OpenIncidents 见 aiops.Engine
func (e *engine) OpenIncidents(ctx context.Context) ([]*aiops.Incident, error) {
	return e.incidentStore.OpenIncidents(ctx)
}

// IncidentClearingSince 见 aiops.Engine：与事件页同一个判断（clearing）
func (e *engine) IncidentClearingSince(clusterID, subjectKey, incidentID string) (time.Time, bool) {
	since, _, ok := e.clearing().ClearingOf(clusterID, subjectKey, incidentID)
	return since, ok
}

// IncidentRecoveryStartedAt 事件最近一次进入恢复观察的时刻
func (e *engine) IncidentRecoveryStartedAt(ctx context.Context, incidentID string) (time.Time, bool) {
	return e.incidentStore.RecoveryStartedAt(ctx, incidentID)
}

// GetIncidentDetail 获取事件详情（没有这起事件为 nil, nil）
func (e *engine) GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	detail, err := e.incidentStore.GetIncident(ctx, incidentID)
	if err != nil || detail == nil {
		return nil, err
	}
	withClearing(e.clearing(), []*aiops.Incident{&detail.Incident}, e.clockNow())
	withEvidenceGaps(e.sm, []*aiops.Incident{&detail.Incident})
	return detail, nil
}

// IncidentLinks 见 aiops.Engine
func (e *engine) IncidentLinks(ctx context.Context, clusterID, incidentID string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	if e.incidentStore == nil {
		return nil, nil
	}
	return e.incidentStore.IncidentLinks(ctx, clusterID, incidentID)
}

// GetClusterRiskSeries 集群风险分 since 之后每分钟的点
func (e *engine) GetClusterRiskSeries(ctx context.Context, clusterID string, since time.Time) ([]aiops.RiskPoint, error) {
	if e.riskRepo == nil {
		return []aiops.RiskPoint{}, nil
	}
	rows, err := e.riskRepo.ListSince(ctx, clusterID, since)
	if err != nil {
		return nil, fmt.Errorf("读集群 %s 的风险分历史: %w", clusterID, err)
	}
	out := make([]aiops.RiskPoint, len(rows))
	for i, p := range rows {
		out[i] = aiops.RiskPoint{At: p.At, Score: p.Score}
	}
	return out, nil
}

// GetIncidentSignals 事件里每个成员各自的异常指标
func (e *engine) GetIncidentSignals(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error) {
	return e.incidentStore.MemberSignals(ctx, incidentID)
}

// GetIncidentStats 获取事件统计
func (e *engine) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) *aiops.IncidentStats {
	return e.incidentStore.GetStats(ctx, clusterID, since)
}

// GetIncidentPatterns 获取历史事件模式
func (e *engine) GetIncidentPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	return e.incidentStore.GetPatterns(ctx, clusterID, entityKey, since)
}

// ==================== 生命周期 ====================

// Start 启动引擎
func (e *engine) Start(ctx context.Context) error {
	// 1. 从数据库恢复基线状态
	if err := e.stateManager.LoadFromDB(ctx); err != nil {
		log.Warn("加载基线状态失败", "err", err)
	}

	// 2. 从数据库恢复依赖图
	clusterIDs, err := e.graphRepo.ListClusterIDs(ctx)
	if err != nil {
		log.Warn("加载依赖图集群列表失败", "err", err)
	}
	for _, cid := range clusterIDs {
		data, err := e.graphRepo.Load(ctx, cid)
		if err != nil || data == nil {
			continue
		}
		graph, err := correlator.Deserialize(data)
		if err != nil {
			log.Warn("反序列化依赖图失败", "cluster", cid, "err", err)
			continue
		}
		e.corr.Update(cid, graph)
	}
	log.Info("依赖图恢复完成", "clusters", len(clusterIDs))

	// 3. 先把复发日志里停机前没写进库的复发补写进去，再从数据库恢复活跃事件到状态机：
	//    读不出来或补写不进时重试，仍不成启动失败（不带着空的、或少了复发的状态评估）
	if e.sm != nil {
		if err := e.restoreActiveIncidents(ctx); err != nil {
			return fmt.Errorf("从库里恢复进行中的事件失败: %w", err)
		}
	}

	// 4. 启动定期 flush + Recovery→Stable 检查 goroutine
	e.bgCtx, e.cancel = context.WithCancel(context.Background())
	e.graphSaver = newGraphSnapshotSaver(e.bgCtx, e.graphRepo)
	if e.riskRepo != nil {
		e.riskHistory = newRiskHistoryRecorder(e.bgCtx, e.riskRepo)
	}

	// 5. 恢复拓扑归并的有效关联（订阅者据此重建抑制）
	e.reloadLinks()
	// 6. 恢复同一时刻一起出问题的组（订阅者据此把一组的通知合成一条）
	e.reloadCoGroups()

	var loops context.Context
	loops, e.stopLoops = context.WithCancel(e.bgCtx)
	e.wg.Add(1)
	go e.flushLoop(loops)

	if e.sm != nil {
		e.wg.Add(1)
		go e.recoveryCheckLoop(loops)
	}

	log.Info("AIOps 引擎已启动", "flushInterval", e.flushInterval)
	return nil
}

// finalFlushTimeout 停机前补写积压的事件写入最多等多久（存储仍卡住时不拖住停机）
const finalFlushTimeout = 10 * time.Second

// Stop 停止引擎（须在不再有快照进来之后）：定时循环正在做的那一轮、状态机在后台交的变化都做完，再取消写库的 ctx、补写积压
func (e *engine) Stop() error {
	if e.stopLoops != nil {
		e.stopLoops()
	}
	e.wg.Wait()
	if e.sm != nil {
		e.sm.Wait()
	}
	if e.cancel != nil {
		e.cancel()
	}
	if e.graphSaver != nil {
		e.graphSaver.wait()
	}
	if e.riskHistory != nil {
		e.riskHistory.wait()
	}

	// 退出前再真的试一次积压的事件写入（退避期内也试，限时）；仍写不进去的只能丢弃（队列只在内存里），逐步留痕。
	// 其中的复发留在复发日志里，下次启动时补写
	if e.incidentStore != nil {
		ctx, cancel := context.WithTimeout(context.Background(), finalFlushTimeout)
		left := e.incidentStore.FlushPendingBeforeExit(ctx)
		cancel()
		if len(left) > 0 {
			log.Error("退出时仍有事件写入未完成，已丢弃", "pending", len(left), "writes", left)
		}
	}

	// 最终 flush
	if err := e.stateManager.FlushToDB(context.Background()); err != nil {
		log.Error("最终 flush 基线状态失败", "err", err)
		return err
	}

	log.Info("AIOps 引擎已停止")
	return nil
}

// ==================== 内部方法 ====================

// buildSLOContext 从 OTelSnapshot 构建 SLO 上下文
func (e *engine) buildSLOContext(clusterID string) *risk.SLOContext {
	if e.sloRepo == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(e.bgCtx, 5*time.Second)
	defer cancel()

	// 获取集群所有 SLO 目标
	targets, err := e.sloRepo.GetTargets(ctx, clusterID)
	if err != nil || len(targets) == 0 {
		return nil
	}

	// 获取最新 OTelSnapshot 中的 Ingress 数据
	timeline, _ := e.store.GetOTelTimeline(clusterID, time.Now().Add(-30*time.Second))
	if len(timeline) == 0 || timeline[len(timeline)-1].Snapshot == nil {
		return nil
	}
	otel := timeline[len(timeline)-1].Snapshot
	if len(otel.SLOIngress) == 0 {
		return nil
	}

	burn, hasData := maxBurnRate(targets, otel.SLOIngress)
	if !hasData {
		return nil
	}

	return &risk.SLOContext{
		MaxBurnRate: burn,
	}
}

// maxBurnRate 各 SLO 目标的错误预算燃烧率取最大值（没有任何目标对得上入口数据时 ok=false）。
// 目标按「域名」登记，入口按 IngressSLO.MatchesHost 找（与 SLO 页面同一规则）；
// 燃烧率按入口的请求数与错误数精确算（slo.BurnRateOfCounts），不用 Agent 四舍五入过的错误率
func maxBurnRate(targets []*database.SLOTarget, ingresses []slo.IngressSLO) (float64, bool) {
	var maxRate float64
	hasData := false
	for _, t := range targets {
		for i := range ingresses {
			if !ingresses[i].MatchesHost(t.Host) {
				continue
			}
			if burn := slocalc.BurnRateOfCounts(ingresses[i].TotalRequests, ingresses[i].TotalErrors, t.AvailabilityTarget); burn > maxRate {
				maxRate = burn
			}
			hasData = true
		}
	}
	return maxRate, hasData
}

// flushLoop 定期将脏状态写入数据库；stop 结束时停下
func (e *engine) flushLoop(stop context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(e.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-stop.Done():
			return
		case <-ticker.C:
			if err := e.stateManager.FlushToDB(e.bgCtx); err != nil {
				log.Error("定期 flush 基线状态失败", "err", err)
			}
		}
	}
}

// mergeAnomalyResults 合并 EMA 路径和确定性路径的异常结果
// 同一 EntityKey+MetricName 时取 Score 更高者
func mergeAnomalyResults(emaResults []*aiops.AnomalyResult, deterministicResults []*aiops.AnomalyResult) []*aiops.AnomalyResult {
	if len(deterministicResults) == 0 {
		return emaResults
	}

	// 用 entityKey|metricName 做索引
	index := make(map[string]int, len(emaResults))
	for i, r := range emaResults {
		key := r.EntityKey + "|" + r.MetricName
		index[key] = i
	}

	for _, dr := range deterministicResults {
		key := dr.EntityKey + "|" + dr.MetricName
		if idx, exists := index[key]; exists {
			// 同指标：取 Score 更高者
			if dr.Score > emaResults[idx].Score {
				emaResults[idx] = dr
			}
		} else {
			emaResults = append(emaResults, dr)
			index[key] = len(emaResults) - 1
		}
	}

	return emaResults
}

// restoreRetryWaits 启动时读没关闭的事件失败后，隔多久再读（逐次加长）；全部用完仍失败则启动失败
var restoreRetryWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

// restoreActiveIncidents 按 restoreRetryWaits 重试 replayThenReload：补写按事件号 + 时刻幂等、读失败之前不改状态机，重试是安全的
func (e *engine) restoreActiveIncidents(ctx context.Context) error {
	err := e.replayThenReload(ctx)
	for _, wait := range restoreRetryWaits {
		if err == nil {
			return nil
		}
		log.Warn("恢复进行中的事件失败（补写复发或读没关闭的事件），稍后重试", "after", wait, "err", err)
		if e.waitRetry(ctx, wait) != nil {
			return err
		}
		err = e.replayThenReload(ctx)
	}
	return err
}

// replayThenReload 复发日志里剩下的先补写进库（不发变化，停机前已发过），再按库里的状态恢复状态机：
// 补写之后状态机读到的是复发之后的状态（警告、次数加一），从那里接着走
func (e *engine) replayThenReload(ctx context.Context) error {
	if _, err := e.incidentStore.ReplayRecurrenceJournal(ctx); err != nil {
		return err
	}
	return e.reloadActiveIncidents(ctx)
}

// waitRetry 等 d 再重试；ctx 结束时提前返回它的错误。测试换成不等的
func (e *engine) waitRetry(ctx context.Context, d time.Duration) error {
	if e.retrySleep != nil {
		return e.retrySleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// reloadActiveIncidents 从 DB 加载未关闭事件，按主体恢复到状态机。
// 条目里随事件走的各项（是否升级过、峰值、严重度、复发次数、发生时刻、观察期起点）都从库里取回。
// 读不出来时返回 error、不动状态机（与「库里没有进行中的事件」区分开）
func (e *engine) reloadActiveIncidents(ctx context.Context) error {
	incidents, err := e.incidentStore.OpenIncidents(ctx)
	if err != nil {
		return err
	}

	count := 0
	now := time.Now()
	for _, inc := range incidents {
		if inc.State == aiops.StateStable {
			continue
		}
		e.restoreExpected(inc)
		if e.restoreExternal(ctx, inc) {
			continue // 告警条件、自带检测（外部探测）开的事件由条件模块自己恢复，不交给状态机；还在进行的放回归并的候选
		}
		if existing := e.sm.GetEntry(inc.ClusterID, inc.Subject); existing != nil {
			continue // 列表按最近活动倒序（OpenIncidents）：同一主体只恢复最近活动的那条
		}
		entry := &aiops.StateMachineEntry{
			ClusterID:       inc.ClusterID,
			SubjectKey:      inc.Subject,
			CurrentState:    inc.State,
			IncidentID:      inc.ID,
			LastEvaluatedAt: now.Unix(),
			ReachedIncident: inc.EscalatedAt != nil,
			PeakRisk:        inc.PeakRisk,
			Severity:        inc.Severity,
			Recurrence:      inc.Recurrence,
			RootCause:       inc.RootCause,
			OccurrenceTimes: e.incidentStore.OccurrenceTimes(ctx, inc.ID, inc.StartedAt),
		}
		if inc.RootCause != "" {
			// 源头开始出问题的时刻只在内存里：重启后取事件开始（不晚于源头出问题后开事件的时刻），之后新出现的成员不会早于它
			entry.RootOnset = inc.StartedAt.Unix()
		}
		// 这一轮异常的起点 = 最近一次「发生」（建事件或复发）；时间线里取全量，不受 24 小时窗口影响
		if n := len(entry.OccurrenceTimes); n > 0 {
			entry.EpisodeStartedAt = entry.OccurrenceTimes[n-1]
		}
		if inc.State == aiops.StateRecovery {
			// 观察期的起点只在内存里，重启后从时间线取回；取不到时由状态机从现在起计
			if startedAt, ok := e.incidentStore.RecoveryStartedAt(ctx, inc.ID); ok {
				entry.RecoveryStartedAt = startedAt.Unix()
			}
		}
		e.sm.RestoreEntry(entry)
		count++
	}
	log.Info("活跃事件恢复到状态机", "count", count)
	return nil
}

// isK8sOnlyEntity 只由 K8s 资源决定在不在的实体（Pod、节点、Job、定时任务）
func isK8sOnlyEntity(entityKey string) bool {
	_, entityType, _ := aiops.SplitEntityKey(entityKey)
	switch entityType {
	case "pod", "node", "job", "cronjob":
		return true
	}
	return false
}

// extractActiveEntityKeys 从快照中提取当前所有活跃实体的 entityKey 集合；
// K8s Service 按 names 换成它并到的链路名实体（与依赖图同一拼法），服务闲着时链路名实体也一直在
func extractActiveEntityKeys(snap *cluster.ClusterSnapshot, otel *cluster.OTelSnapshot, names aiops.ServiceEntityNames) map[string]bool {
	keys := make(map[string]bool, len(snap.Pods)+len(snap.Nodes)+len(snap.Services))
	svcKeys := aiops.ServiceKeyIndexOf(otel) // 服务实体键带环境，与依赖图同一认法（correlator.BuildFromSnapshot）

	for i := range snap.Pods {
		pod := &snap.Pods[i]
		keys[aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)] = true
	}
	for i := range snap.Nodes {
		node := &snap.Nodes[i]
		keys[aiops.EntityKey(aiops.ClusterScope, "node", node.GetName())] = true
	}
	for i := range snap.Services {
		svc := &snap.Services[i]
		keys[svcKeys.K8sServiceKey(names, svc.Summary.Namespace, svc.Summary.Name)] = true
	}
	for i := range snap.Ingresses {
		ing := &snap.Ingresses[i]
		keys[aiops.EntityKey(ing.Summary.Namespace, "ingress", ing.Summary.Name)] = true
	}
	for i := range snap.Jobs {
		keys[aiops.EntityKey(snap.Jobs[i].Namespace, "job", snap.Jobs[i].Name)] = true
	}
	for i := range snap.CronJobs {
		keys[aiops.EntityKey(snap.CronJobs[i].Namespace, "cronjob", snap.CronJobs[i].Name)] = true
	}
	if otel != nil {
		for _, ing := range otel.SLOIngress {
			keys[aiops.IngressEntityKey(ing.ServiceKey)] = true
		}
		// Enhanced: APM 服务实体
		for _, svc := range otel.APMServices {
			keys[aiops.ServiceKey(svc.Namespace, svc.Name, svc.Environment)] = true
		}
		// Enhanced: logs 虚拟实体 + 有错误日志的服务实体（与 APM 服务同一拼法；
		// 只靠日志露面的服务不登记就会每轮被当成已消失，基线永远停在冷启动）
		if otel.LogsSummary != nil {
			keys[aiops.EntityKey(aiops.ClusterScope, "logs", "global")] = true
			for _, se := range otel.LogsSummary.ServiceErrors {
				keys[svcKeys.ResolveReported(se.Namespace, se.Service, se.Environment).Key()] = true
			}
		}
	}
	return keys
}

// recoveryCheckLoop 定期关闭观察期已满的事件，并把失联的主体按「失联」关闭；stop 结束时停下
func (e *engine) recoveryCheckLoop(stop context.Context) {
	defer e.wg.Done()
	ticker := time.NewTicker(10 * time.Minute) // 每 10 分钟检查一次
	defer ticker.Stop()

	for {
		select {
		case <-stop.Done():
			return
		case <-ticker.C:
			e.sm.CheckRecoveryToStable(e.bgCtx)
			e.sm.CleanupStaleEntries(e.bgCtx, 30*time.Minute)
		}
	}
}
