// 一个服务的详情：都从最新快照里取（链路统计、拓扑、接口、1 小时序列、按对应规则认到的工作负载与它的 K8s 事件）；
// 没有链路数据的服务（带选择器的 K8s Service）也能取，链路那几部分为空。
// 名字给链路里的服务名或 K8s Service 名都行：先认成链路里的那一个（TracedServiceNamed），下面每一部分都按它取
package services

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/api/query/sloview"
	"AtlHyper/atlhyper_master/services/callgraph"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// GetServiceDetail 一个服务的详情；没有快照，或链路里（含最近 7 天见过的）没有、也没有同名带选择器的 K8s Service 时返回 (nil, nil)；
// 存储还没就绪、没查到时 model.ErrSnapshotNotReady。
// env 为 nil = 没指定环境：只有一个环境时就用它，有几个时 EnvironmentRequired（链路那几部分不合在一起算）；指向一个值 = 看这个环境（空串 = 未标环境）
func (q *ServicesQuery) GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	if apmUnread(snap, win, cluster.OTelSignalAPMServices) {
		return nil, model.ErrSnapshotNotReady
	}
	// 引擎的实体按最新的快照建：不带环境时按最新快照里这个服务的环境认实体（只有一个环境时就是它）
	live := snap
	asked := model.ServiceNameRef{Namespace: namespace, Name: name}
	namespace, name, env = tracedServiceNamed(live, namespace, name, env)
	entityKey := serviceEntityKey(live, namespace, name, env)
	window := apmDataWindow(snap, win)
	snap = withAPMWindow(snap, win)
	var risk *aiops.EntityRisk
	if q.aiopsEngine != nil {
		for _, r := range q.aiopsEngine.GetEntityRisks(clusterID, "", 0) {
			if r.EntityType == "service" && r.EntityKey == entityKey {
				risk = r
			}
		}
	}
	out := serviceDetail(snap, clusterID, namespace, name, risk, env)
	if out != nil {
		out.OperationsUnread = apmUnread(live, win, cluster.OTelSignalAPMOperations)
	}
	if out != nil && !out.EnvironmentRequired {
		out.Service = withIncident(out.Service, activeIncidentRoots(ctx, q.aiopsEngine, clusterID).idOf(live, namespace, name, detailEnv(out.Service, env)))
		if out.Service.Traced {
			releases, err := q.releasesOf(ctx, clusterID)
			if err != nil {
				return nil, err
			}
			rowEnv := out.Service.Environment
			out.Release = releases.of(serviceresolve.Of(snap).ResolveServiceEnv(namespace, name, &rowEnv), namespace, name, rowEnv)
			out.Service = withRelease(out.Service, out.Release)
		}
	}
	if out != nil && (asked.Namespace != namespace || asked.Name != name) {
		out.ViaK8sService = &asked
	}
	if out != nil {
		out.Window = window
		if q.Stored != nil {
			out.OperationsFrom = q.Stored.OperationsFrom(clusterID, window.From)
		}
		out.SeenInTraces = out.SeenInTraces || serviceresolve.Of(live).KnownInTraces(namespace, name)
		out.EntryHosts = entryHostsOf(snap, serviceresolve.Of(snap).BackendKeysOf(namespace, name))
	}
	if out != nil && q.aiopsEngine != nil {
		baseline := q.aiopsEngine.GetBaseline(clusterID, entityKey)
		out.Abnormal, out.Ranges = abnormalMetrics(baseline), metricRanges(baseline)
		out.Series.RPSBand, out.Series.ErrorBand = metricBand(baseline, aiops.MetricAPMRequests), metricBand(baseline, aiops.MetricAPMErrorRate)
		out.Series.P99Band = metricBand(baseline, aiops.MetricAPMP99Latency)
	}
	if out != nil && q.SLOTargets != nil {
		targets, err := q.SLOTargets.GetSLOTargets(ctx, clusterID)
		if err != nil {
			return nil, fmt.Errorf("读 SLO 目标: %w", err)
		}
		if host, ms, ok := sloview.ServiceLatencyTarget(snap.EntryRoutes(), targets, serviceresolve.Of(snap).BackendKeysOf(namespace, name)...); ok {
			out.LatencyTarget = &model.ServiceLatencyTarget{Host: host, P95Ms: ms}
		}
	}
	return out, nil
}

// TracedServiceNamed 按名字（链路里的服务名或 K8s Service 名）查服务时查的是链路里的哪一个（规则见 serviceresolve.Resolver.ServiceNamed）。
// 没给环境而 K8s Service 的落点认得出环境时补上那个环境；对不上、没有快照时原样
func (q *ServicesQuery) TracedServiceNamed(_ context.Context, clusterID, namespace, name string, env *string) (string, string, *string, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return "", "", nil, err
	}
	ns, n, e := tracedServiceNamed(snap, namespace, name, env)
	return ns, n, e, nil
}

func tracedServiceNamed(snap *cluster.ClusterSnapshot, namespace, name string, env *string) (string, string, *string) {
	if snap == nil {
		return namespace, name, env
	}
	id, viaK8s := serviceresolve.Of(snap).ServiceNamed(namespace, name)
	if viaK8s && env == nil && id.Env != "" {
		env = &id.Env
	}
	return id.Namespace, id.Name, env
}

// ServiceUsualRanges 一个服务每项有基线的指标平时的范围（服务名按对应规则认成引擎里的实体，与服务详情同一份）
func (q *ServicesQuery) ServiceUsualRanges(_ context.Context, clusterID, namespace, name string, env *string) ([]model.ServiceMetricRange, error) {
	if q.aiopsEngine == nil {
		return []model.ServiceMetricRange{}, nil
	}
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	return metricRanges(q.aiopsEngine.GetBaseline(clusterID, serviceEntityKey(snap, namespace, name, env))), nil
}

func serviceDetail(snap *cluster.ClusterSnapshot, clusterID, ns, name string, risk *aiops.EntityRisk, env *string) *model.ServiceDetailView {
	otel := snap.OTel
	if otel == nil {
		otel = &cluster.OTelSnapshot{}
	}
	pick := pickServiceEnvironment(otel.APMServices, ns, name, env)
	a := pick.row
	var svc *cluster.Service
	for i := range snap.Services {
		if snap.Services[i].Summary.Namespace == ns && snap.Services[i].Summary.Name == name {
			svc = &snap.Services[i]
		}
	}
	// 所选时段里没有请求的链路名：最近 7 天见过就照样打开（统计为空），运行时、剖析页签才有地方显示
	seen := a != nil || pick.required || serviceresolve.Of(snap).KnownInTraces(ns, name)
	if !seen && (svc == nil || !isK8sService(svc)) {
		return nil
	}
	var ts *cluster.APMServiceTimeSeries
	if !pick.required {
		ts = detailSeriesOf(otel.APMTimeSeries, ns, name, pick.env)
	}
	// K8s 对象按这个环境的落点认（要先选环境时不分环境）
	var target serviceresolve.ServiceTarget
	if pick.required {
		target = serviceresolve.Of(snap).ResolveService(ns, name)
	} else {
		target = serviceresolve.Of(snap).ResolveServiceEnv(ns, name, &pick.env)
	}
	row := serviceRow(ns, name, a, ts, servicePods(target.Pods), risk)
	row.Environment = pick.env
	row.Outside = model.OutsideInSnapshot(otel, a, apm.ServiceRef{Namespace: ns, Name: name, Environment: pick.env})
	row.K8s, row.Sampling = serviceK8sRef(target), model.MeteredIndexOf(snap.OTel).SamplingOf(a)
	out := &model.ServiceDetailView{
		Service:             row,
		SeenInTraces:        seen,
		Environments:        pick.environments,
		EnvironmentRequired: pick.required,
		Series:              detailSeries(ts),
		Operations:          []model.ServiceOperation{},
		FailingOperations:   []model.ServiceOperation{},
		Callers:             []model.ServiceCall{},
		EntryHosts:          []string{},
		Abnormal:            []model.ServiceAbnormalMetric{},
		Ranges:              []model.ServiceMetricRange{},
		Callees:             []model.ServiceCall{},
		Events:              []model.EventLog{},
	}
	// 接口统计按（命名空间，服务名，环境）取；旧版 Agent 的行不带命名空间，只按服务名记：链路里没有它时不取，免得拿到别的命名空间里同名服务的
	if a != nil {
		out.Operations, out.FailingOperations = convert.ServiceOperations(apm.OperationsOf(otel.APMOperations, name, apm.ServiceScope{Namespace: ns, Env: &pick.env}))
	}
	// 调用关系两头都带命名空间（callgraph）：被调方没起来、这段时间没有它自己的段时，调用方记的照样列出
	out.Callers, out.Callees, out.CalleesUnresolved, out.CallsTruncated = serviceCalls(callgraph.Build(snap, otel.APMTopology), apm.ServiceNodeID(ns, name, pick.env))
	behind := databasesBehind(snap)
	for i := range out.Callees {
		if c := &out.Callees[i]; c.Type == callgraph.KindDatabase {
			c.Middleware = behind(apm.ServiceNodeID(ns, name, pick.env), c.Name)
		}
	}
	out.Usage = serviceUsage(target.Pods)
	wl, refs := serviceWorkload(snap, target)
	out.Workload = wl
	if refs != nil {
		out.Events = convert.EventLogs(eventsAbout(snap.Events, target.K8sNamespace, refs), clusterID)
	}
	return out
}

// detailSeriesOf 详情的曲线：快照里按（命名空间，服务名，环境）对上的那条；按时间窗只查这个服务的那一条
// （单个服务的查询给了环境时已按环境筛；没给环境时这个服务只有一个环境）
func detailSeriesOf(all []cluster.APMServiceTimeSeries, ns, name, env string) *cluster.APMServiceTimeSeries {
	if ts := seriesByRef(all)[apm.ServiceRef{Namespace: ns, Name: name, Environment: env}]; ts != nil {
		return ts
	}
	if len(all) == 1 && all[0].Namespace == ns && all[0].ServiceName == name && all[0].StepSeconds > 0 {
		return &all[0]
	}
	return nil
}

// detailSeries 三张图的曲线：按窗口查的分桶曲线整段给（点数由 Agent 随范围定）；快照的汇聚曲线取最近 60 个点
func detailSeries(ts *cluster.APMServiceTimeSeries) model.ServiceDetailSeries {
	s := model.ServiceDetailSeries{StepSeconds: model.SeriesStepOf(ts), At: []string{}, RPS: []float64{}, ErrorPct: []float64{}, P50Ms: []float64{}, P95Ms: []float64{}, P99Ms: []float64{}}
	if ts == nil {
		return s
	}
	pts := ts.Points
	if ts.StepSeconds <= 0 && len(pts) > 60 {
		pts = pts[len(pts)-60:]
	}
	for _, p := range pts {
		s.At = append(s.At, p.Timestamp.UTC().Format(time.RFC3339))
		s.RPS = append(s.RPS, p.RPS)
		s.ErrorPct = append(s.ErrorPct, Round2((1-p.SuccessRate)*100))
		s.P50Ms = append(s.P50Ms, p.P50Ms)
		s.P95Ms = append(s.P95Ms, p.P95Ms)
		s.P99Ms = append(s.P99Ms, p.P99Ms)
	}
	return s
}

// serviceCalls 合成的调用边里以它为终点的（谁调用它）与以它为起点的（它调用谁），以及它调的认不出的对端
func serviceCalls(g *callgraph.Graph, id string) (callers, callees []model.ServiceCall, unresolved model.ServiceCallsUnresolved, truncated bool) {
	callers, callees = []model.ServiceCall{}, []model.ServiceCall{}
	for _, e := range g.Edges {
		if e.Target == id {
			c := serviceCallOf(e, e.SourceNamespace, e.SourceName, callgraph.KindService)
			c.TimeSharePct = 0
			callers = append(callers, c)
		}
		if e.Source == id {
			callees = append(callees, serviceCallOf(e, e.TargetNamespace, e.TargetName, e.Kind))
		}
	}
	sort.SliceStable(callers, func(i, j int) bool { return callers[i].RPS > callers[j].RPS })
	sort.SliceStable(callees, func(i, j int) bool { return callees[i].TimeSharePct > callees[j].TimeSharePct })
	if u, ok := g.Unresolved[id]; ok {
		unresolved = model.ServiceCallsUnresolved{Peers: u.Peers, Calls: u.Calls}
		if u.Calls > 0 {
			unresolved.ErrorPct = Round2(float64(u.Errors) / float64(u.Calls) * 100)
		}
	}
	return callers, callees, unresolved, g.Truncated
}

// serviceCallOf 合成的一条调用边写成调用表的一行（另一头是 namespace/name）：数按 Basis 那一方的，被调方自己记的另给
func serviceCallOf(e callgraph.Edge, namespace, name, kind string) model.ServiceCall {
	c := model.ServiceCall{Name: name, Namespace: namespace, Type: kind, RPS: e.RPS, AvgMs: e.AvgMs, ErrorPct: Round2(e.ErrorRate * 100), P95Ms: e.P95Ms, MaxMs: e.MaxMs,
		TimeSharePct: e.TimeSharePct, Basis: e.Basis, Mismatch: e.Mismatch}
	if e.Callee != nil {
		calls := e.Callee.Calls
		c.CalleeCalls = &calls
		if calls > 0 {
			errPct, p95 := Round2(e.Callee.ErrorRate*100), e.Callee.P95Ms
			c.CalleeErrorPct, c.CalleeP95Ms = &errPct, &p95
		}
	}
	return c
}

// entryHostsOf 后端是这几个 K8s Service 之一的对外入口（去重、排序）
func entryHostsOf(snap *cluster.ClusterSnapshot, backendKeys []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range backendKeys {
		for _, h := range snap.HostsOf(k) {
			if !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
	}
	sort.Strings(out)
	return out
}
