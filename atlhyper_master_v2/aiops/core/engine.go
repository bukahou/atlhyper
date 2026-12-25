// atlhyper_master_v2/aiops/core/engine.go
// AIOps 引擎核心: OnSnapshot 编排图更新 + 基线检测 + 风险评分 + 状态机评估
package core

import (
	"context"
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
	"AtlHyper/atlhyper_master_v2/aiops/sustained"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/detector"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/platformhealth"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/atlhyper_master_v2/telemetrygap"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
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
	// telemetry 监控数据断没断（通知那一侧读同一份）；nil = 不判
	telemetry *telemetrygap.Memory
	sustained *sustained.Tracker // 各服务比平时差、一直没好的（sustained.go）；nil = 不判
	newUsuals newUsuals          // 其中人认作了新的平时的（new_usual.go）
	memory    memoryTrends       // 各容器的内存一天之内会不会涨到上限（memory_filling.go）
	amounts   windowAmounts      // 入口与日志最近一阵的合计：看是不是在好转（easing.go）
	// memoryKills 各工作负载上一次因为内存撑满被终止告诉人是什么时候（memory_kill.go）
	memoryKills memoryKills
	// outages 各工作负载从什么时候起一个能接请求的副本都没有（all_down.go）
	outages workloadOutages
	podless podlessWorkloads // 要几个副本、却一个 Pod 都没有的（no_pods.go）
	// ended 已经跑完或被赶走、对象还留着的 Pod（ended_pods.go）
	ended endedPods
	// behind 各服务背后的工作负载，认得出人停掉的（stopped_services.go）
	behind behindServices

	// 事件变化的订阅者（Start 之前注册，之后只读）
	transitionSubscribers []func(aiops.IncidentTransition)

	// 拓扑归并：各集群当前有效的关联与关联变化的订阅者
	links           linkState
	linkSubscribers []func(aiops.IncidentLink)
	// external 引擎外（告警条件、自带检测）开的、还在进行的事件：归并的另一类候选（只能挂到别人下面）
	external externalActive
	// logWriters 集群的错误日志是谁写的：归并时集群日志那一起挂到它们下面（log_writers.go）
	logWriters logWriters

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
	// tenants 节点出事时上面有谁（node_tenants.go）
	tenants nodeTenants
	// platform 集群底层（节点之间、磁盘、etcd、DNS）的判断；nil = 不看
	platform platformhealth.Watcher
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
	// blinks 断一阵好一阵的工作负载（blinking.go）
	blinks blinkingWorkloads
}

// OnSnapshot 快照更新时触发
func (e *engine) OnSnapshot(clusterID string) {
	defer e.newUsuals.round(clusterID)()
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
	telemetry := e.telemetry.Observe(clusterID, snap, e.clockNow())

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

	// 2. 清理已不存在于快照中的实体基线状态（防止滚动更新后旧 Pod 状态残留）。
	// 快照没带 OTel（Agent 刚启动、第一份还没查完 ClickHouse 等）时，服务、入口、日志的实体都不在活跃集合里，
	// 不能据此判定它们消失：这一轮只判 K8s 来的 Pod 与节点。监控数据断着（采集器停了）时窗口走空，同样不能当成它们消失
	activeKeys := extractActiveEntityKeys(snap, otel, names)
	var judged func(entityKey string) bool
	if otel == nil || telemetry.Broken {
		judged = isK8sOnlyEntity
	}
	if removed := e.stateManager.CleanupStaleEntities(clusterID, activeKeys, judged); removed > 0 {
		log.Debug("清理过期基线状态", "cluster", clusterID, "removed", removed)
	}

	// 3. 提取指标并进行基线检测（路径 A: EMA+3σ）
	points := baseline.ExtractMetrics(clusterID, snap, otel)
	if len(points) == 0 && !e.watchesPlatform(snap) { // 底层出事时 K8s 与指标可能一起采不到，检查结果照样要判
		return
	}

	results := e.stateManager.UpdateAt(clusterID, points, e.clockNow())
	results = e.unlikeUsualFailures(clusterID, otel, results, targets)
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
	deterministicResults = append(deterministicResults, e.heldCronFailures(clusterID, snap, detectAt.Unix())...)
	// Enhanced: OTel 确定性异常（APM 高错误率/高延迟、日志错误尖峰）
	// otel==nil 时函数内部直接 return nil，不影响 Basic 层
	otelDeterministic := e.unlikeUsualFailures(clusterID, otel, baseline.ExtractOTelDeterministicAnomalies(otel), targets)
	// 链路里另一个名字的服务信号换到它归属的实体上；换过的这一轮状态机按原来的服务键过滤后重新取同一指标的最高分（roundEvidence）
	var rerank []*aiops.AnomalyResult
	routed := routeServiceSignals(targets, otelDeterministic) > 0
	otelDeterministic = e.unlikeUsual(clusterID, otelDeterministic)
	if routed {
		rerank = otelDeterministic
	}
	deterministicResults = append(deterministicResults, otelDeterministic...)
	results = mergeAnomalyResults(results, deterministicResults)
	// 正在被删除的 Pod：没就绪 / 不在运行的原因写成正在被删除（异常照报）
	baseline.MarkPodDeletion(results, snap)

	e.amounts.observe(clusterID, otel, e.clockNow())
	worse := e.observeSustained(clusterID, snap, graph, targets, telemetry, keepOpen)
	e.cacheAnomalies(clusterID, results, worse)
	e.logWriters.observe(clusterID, otel, results, e.clockNow())
	if len(results) > 0 || e.watchesPlatform(snap) {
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
			ev := e.roundEvidence(clusterID, snap, telemetry, graph, results, rerank)
			e.evaluateSubjects(clusterID, snap, e.scorer.GetEntityRiskMap(clusterID), ev, e.observeNodeDowns(clusterID, snap, e.clockNow()), worse...)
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
	worse ...sustained.Finding,
) {
	subjects := subject.ResolveSubjects(snap)
	relearning := e.legacyServices.alias(clusterID, entityRisks, subjects, e.sm, e.stateManager, e.clockNow())
	subjectRisks := subject.AggregateBySubject(entityRisks, subjects)
	ev.attach(subjectRisks, subjects)
	attachServing(subjectRisks, snap)
	e.blinks.hold(clusterID, subjectRisks, e.clockNow())
	markRelearning(subjectRisks, relearning)
	overlayNodeDowns(subjectRisks, snap, downs)
	e.overlayNoPods(clusterID, snap, subjects, subjectRisks, e.clockNow())
	e.markAllDown(clusterID, snap, subjectRisks, downs, e.clockNow())
	overlayPlatformFaults(subjectRisks, e.observePlatform(clusterID, snap, downs, e.clockNow()))
	overlaySustained(subjectRisks, subjects, worse)
	e.overlayStuckRollouts(clusterID, snap, subjectRisks, e.clockNow())
	e.overlayMemoryFilling(clusterID, snap, subjects, subjectRisks, e.clockNow())
	e.sm.EvaluateWithAbsence(e.bgCtx, clusterID, subjectRisks, ev.absenceCheck())
	e.reviewExpectedDetected(clusterID, subjectRisks)
	now := e.clockNow()
	e.recordActiveSignals(clusterID, subjectRisks, now)
	e.newUsuals.noteSignals(clusterID, subjectRisks)
	if e.corr != nil {
		e.tenants.observe(clusterID, e.corr.GetGraph(clusterID), subjects, downs)
	}
	e.ended.observe(clusterID, snap, subjects, now)
	round := e.updateLinks(clusterID, subjects, now)
	e.updateImpacts(clusterID, snap, round, now)
	e.recordK8sEvents(clusterID, snap, round, now)
}
