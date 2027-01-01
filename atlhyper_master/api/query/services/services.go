// 新界面的服务列表：链路数据里的服务 + 最近 1 小时的曲线 + 按服务名对应规则认到的 Pod + AIOps 风险给出的状态，按影响排序；
// 另列没有链路数据的服务（带选择器的 K8s Service）
package services

import (
	"context"
	"math"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// seriesPoints 清单上的小曲线最多几个点
const seriesPoints = 60

// operationsReader 接口与调用从哪一刻起才有数（LongHistoryReader 的一部分）
type operationsReader interface {
	OperationsFrom(clusterID string, from time.Time) *time.Time
}

// ServicesQuery 服务列表（满足 service.QueryServices）
type ServicesQuery struct {
	store       datahub.Store
	aiopsEngine aiops.Engine
	SLOTargets  sloTargetsReader // 可选：延迟图的目标线；nil 时没有
	Releases    recentReleaseReader
	Colors      ServiceColorReader // 可选；nil 时服务都是灰的
	Stored      operationsReader   // 可选；nil 时详情不写接口从哪一刻起才有数
}

// sloTargetsReader 读集群的 SLO 目标（服务的延迟目标线用）
type sloTargetsReader interface {
	GetSLOTargets(ctx context.Context, clusterID string) ([]model.SLOTargetResponse, error)
}

// NewServicesQuery 创建服务列表查询；aiopsEngine 为 nil 时状态都是 unknown
func NewServicesQuery(store datahub.Store, aiopsEngine aiops.Engine) *ServicesQuery {
	return &ServicesQuery{store: store, aiopsEngine: aiopsEngine}
}

// ListServiceRows 服务列表；集群还没有快照时返回 (nil, nil)，有快照但没有链路数据时是空列表（没有数据 ≠ 取数失败），
// 存储还没就绪、没查到时 model.ErrSnapshotNotReady。
// scope 只列这个范围里的行（环境的个数照样数全部行）
func (q *ServicesQuery) ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, scope apm.ServiceScope) (*model.ServiceListView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	if apmUnread(snap, win, cluster.OTelSignalAPMServices) {
		return nil, model.ErrSnapshotNotReady
	}
	window := apmDataWindow(snap, win)
	snap = withAPMWindow(snap, win)
	if snap.OTel == nil {
		snap = &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	}
	risks := map[string]*aiops.EntityRisk{}
	if q.aiopsEngine != nil {
		for _, r := range q.aiopsEngine.GetEntityRisks(clusterID, "", 0) {
			if r.EntityType == "service" {
				risks[r.EntityKey] = r
			}
		}
	}
	releases, err := q.releasesOf(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	view := serviceListView(snap, risks, activeIncidentRoots(ctx, q.aiopsEngine, clusterID), releases, scope)
	view.Window = window
	return view, nil
}

// serviceListView roots 为进行中事件的源头，按服务名对应规则落到行上，列表上标「源头」。
// 一行 =（命名空间，服务名，环境）；只列 scope 里的行（环境的个数照样数全部行）
func serviceListView(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk, roots incidentRoots, releases RecentReleases, scope apm.ServiceScope) *model.ServiceListView {
	series := seriesByRef(snap.OTel.APMTimeSeries)

	type ranked struct {
		row  model.ServiceRow
		risk float64
	}
	rows := make([]ranked, 0, len(snap.OTel.APMServices))
	nsCount, envCount := map[string]int{}, map[string]int{}
	riskOf, metered := newServiceRiskIndex(snap, risks), model.MeteredIndexOf(snap.OTel)
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		envCount[a.Environment]++
		if !scope.Matches(a.Namespace, a.Environment) {
			continue
		}
		risk := riskOf.of(a.Namespace, a.Name, &a.Environment)
		target := serviceresolve.Of(snap).ResolveServiceEnv(a.Namespace, a.Name, &a.Environment)
		row := serviceRow(a.Namespace, a.Name, a, series[a.Ref()], servicePods(target.Pods), risk)
		row.K8s, row.Sampling = serviceK8sRef(target), metered.SamplingOf(a)
		row = withIncident(row, roots.idOf(snap, a.Namespace, a.Name, &a.Environment))
		r := ranked{row: withRelease(row, releases.of(target, a.Namespace, a.Name, a.Environment))}
		if risk != nil {
			r.risk = risk.RFinal
		}
		rows = append(rows, r)
		nsCount[a.Namespace]++
	}
	// 按影响：严重 > 注意 > 其余；同档按风险分，再按请求量
	toneRank := map[model.Tone]int{model.ToneCrit: 0, model.ToneWarn: 1}
	rank := func(t model.Tone) int {
		if v, ok := toneRank[t]; ok {
			return v
		}
		return 2
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ra, rb := rank(a.row.Status.Tone), rank(b.row.Status.Tone); ra != rb {
			return ra < rb
		}
		if a.risk != b.risk {
			return a.risk > b.risk
		}
		return a.row.RPS > b.row.RPS
	})

	out := &model.ServiceListView{Items: make([]model.ServiceRow, len(rows)), Untraced: []model.ServiceRow{},
		Facets:            model.ServiceFacets{Namespaces: []model.NamespaceFacet{}, Environments: model.EnvironmentFacetsOf(envCount)},
		SeriesStepSeconds: model.SnapshotSeriesStepSeconds}
	for _, ts := range series {
		out.SeriesStepSeconds = model.SeriesStepOf(ts) // 同一次查询的曲线桶长相同
		break
	}
	ids := make([]model.ServiceIdentity, len(rows))
	for i := range rows {
		out.Items[i] = rows[i].row
		ids[i] = model.ServiceIdentity{Name: rows[i].row.Name, Namespace: rows[i].row.Namespace, Environment: rows[i].row.Environment}
	}
	for i, by := range model.DistinguishSameNames(ids) {
		out.Items[i].DistinguishBy = by
	}
	out.Facets.Health = model.ServiceHealthOf(out.Items)
	out.Apps = serviceApps(snap, out.Items, series)
	for _, g := range groupByWorkload(snap, UntracedServices(snap)) {
		if scope.EnvGroup != "" && apm.EnvGroupOf(g.namespace, "") != scope.EnvGroup {
			continue
		}
		target := serviceresolve.Of(snap).ResolveService(g.namespace, g.name)
		row := serviceRow(g.namespace, g.name, nil, nil, servicePods(target.Pods), riskOf.of(g.namespace, g.name, nil))
		row.K8s = serviceK8sRef(target)
		row.AlsoServices = g.also
		out.Untraced = append(out.Untraced, row)
	}
	for ns, n := range nsCount {
		out.Facets.Namespaces = append(out.Facets.Namespaces, model.NamespaceFacet{Name: ns, Count: n})
	}
	sort.Slice(out.Facets.Namespaces, func(i, j int) bool {
		a, b := out.Facets.Namespaces[i], out.Facets.Namespaces[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Name < b.Name
	})
	return out
}

// seriesByRef 曲线按（命名空间，服务名，环境）对行
func seriesByRef(all []cluster.APMServiceTimeSeries) map[apm.ServiceRef]*cluster.APMServiceTimeSeries {
	out := make(map[apm.ServiceRef]*cluster.APMServiceTimeSeries, len(all))
	for i := range all {
		ts := &all[i]
		out[apm.ServiceRef{Namespace: ts.Namespace, Name: ts.ServiceName, Environment: ts.Environment}] = ts
	}
	return out
}

func serviceRow(ns, name string, a *apm.APMService, ts *cluster.APMServiceTimeSeries, pods *model.ServicePods, risk *aiops.EntityRisk) model.ServiceRow {
	row := model.ServiceRow{
		Name: name, Namespace: ns, Pods: pods, AlsoServices: []string{}, Outside: model.OutsideOf(a, ns),
		Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}},
		Status: ServiceStatus(risk),
	}
	if model.ServiceOwnTrouble(row.Status.Code) {
		row.ErrorsHigh, row.LatencyHigh = hasSignal(risk, aiops.SignalAPMErrors), hasSignal(risk, aiops.SignalAPMLatency)
	}
	if a != nil {
		row.Environment = a.Environment
		row.Traced, row.RPS, row.P50Ms, row.P95Ms, row.P99Ms = true, a.RPS, a.P50Ms, a.P95Ms, a.P99Ms
		if a.SpanCount > 0 {
			row.ErrorPct = Round2((1 - a.SuccessRate) * 100)
		}
	}
	if ts != nil {
		pts := ts.Points
		if len(pts) > seriesPoints {
			pts = pts[len(pts)-seriesPoints:]
		}
		for _, p := range pts {
			row.Series.RPS = append(row.Series.RPS, p.RPS)
			row.Series.P95Ms = append(row.Series.P95Ms, p.P95Ms)
		}
	}
	return row
}

// servicePods 服务的 Pod 就绪数与总数（Pod 按 serviceresolve.Resolver.ResolveServiceEnv 认，与依赖图、运行时、剖析同一个规则；已结束的 Pod 不算）；对不上时为 nil
func servicePods(pods []*cluster.Pod) *model.ServicePods {
	if pods == nil {
		return nil
	}
	out := &model.ServicePods{}
	for _, p := range pods {
		if p.IsSucceeded() || p.IsFailed() {
			continue
		}
		out.Total++
		if p.IsReady() {
			out.Ready++
		}
	}
	return out
}

// isK8sService 带选择器的 K8s Service 才算服务：没有选择器的（ExternalName、手配 Endpoints）不指向集群里的 Pod
func isK8sService(s *cluster.Service) bool { return len(s.Selector) > 0 }

func Round2(v float64) float64 { return math.Round(v*100) / 100 }
