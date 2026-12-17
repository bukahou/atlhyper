// atlhyper_master_v2/service/query/services.go
// 新界面的服务列表：链路数据里的服务 + 最近 1 小时的曲线 + 按服务名对应规则认到的 Pod + AIOps 风险给出的状态，按影响排序；
// 另列没有链路数据的服务（带选择器的 K8s Service）
package query

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ServicesQuery 服务列表（满足 service.QueryServices）
type ServicesQuery struct {
	store       datahub.Store
	aiopsEngine aiops.Engine
	sloTargets  sloTargetsReader // 可选：延迟图的目标线；nil 时没有
}

// sloTargetsReader 读集群的 SLO 目标（服务的延迟目标线用）
type sloTargetsReader interface {
	GetSLOTargets(ctx context.Context, clusterID string) ([]model.SLOTargetResponse, error)
}

// NewServicesQuery 创建服务列表查询；aiopsEngine 为 nil 时状态都是 unknown
func NewServicesQuery(store datahub.Store, aiopsEngine aiops.Engine) *ServicesQuery {
	return &ServicesQuery{store: store, aiopsEngine: aiopsEngine}
}

// ListServiceRows 服务列表；集群还没有快照时返回 (nil, nil)，有快照但没有链路数据时是空列表（没有数据 ≠ 取数失败）。
// env 为 nil = 全部环境；指向一个值 = 只列这个环境的行（空串 = 未标环境）
func (q *ServicesQuery) ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, env *string) (*model.ServiceListView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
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
	view := serviceListView(snap, risks, activeIncidentRoots(ctx, q.aiopsEngine, clusterID), env)
	view.Window = model.WindowLast(int(apm.SnapshotWindow/time.Minute), time.Now()) // 没给时间窗：快照的最近 15 分钟
	if win != nil && win.Range != nil {
		view.Window = *win.Range
	}
	return view, nil
}

// serviceListView roots 为进行中事件的源头，按服务名对应规则落到行上，列表上标「源头」。
// 一行 =（命名空间，服务名，环境）；env 非 nil 时只列这个环境的行（环境的个数照样数全部行）
func serviceListView(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk, roots incidentRoots, env *string) *model.ServiceListView {
	series := seriesByRef(snap.OTel.APMTimeSeries)

	type ranked struct {
		row  model.ServiceRow
		risk float64
	}
	rows := make([]ranked, 0, len(snap.OTel.APMServices))
	nsCount, envCount := map[string]int{}, map[string]int{}
	riskOf := newServiceRiskIndex(snap, risks)
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		envCount[a.Environment]++
		if env != nil && a.Environment != *env {
			continue
		}
		risk := riskOf.of(a.Namespace, a.Name, &a.Environment)
		target := snap.ResolveServiceEnv(a.Namespace, a.Name, &a.Environment)
		row := serviceRow(a.Namespace, a.Name, a, series[a.Ref()], servicePods(target.Pods), risk)
		row.K8s = serviceK8sRef(target)
		r := ranked{row: row}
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
		Facets:            model.ServiceFacets{Namespaces: []model.NamespaceFacet{}, Environments: environmentFacets(envCount)},
		SeriesStepSeconds: model.SnapshotSeriesStepSeconds}
	for _, ts := range series {
		out.SeriesStepSeconds = model.SeriesStepOf(ts) // 同一次查询的曲线桶长相同
		break
	}
	ids := make([]model.ServiceIdentity, len(rows))
	for i := range rows {
		out.Items[i] = rows[i].row
		out.Items[i].IncidentID = roots.idOf(snap, rows[i].row.Namespace, rows[i].row.Name, rowEnv(rows[i].row))
		ids[i] = model.ServiceIdentity{Name: rows[i].row.Name, Namespace: rows[i].row.Namespace, Environment: rows[i].row.Environment}
	}
	for i, by := range model.DistinguishSameNames(ids) {
		out.Items[i].DistinguishBy = by
	}
	for _, g := range groupByWorkload(snap, untracedServices(snap)) {
		target := snap.ResolveService(g.namespace, g.name)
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

// environmentFacets 各环境几行：按个数从多到少、同数按名字，未标环境（空串）排最后
func environmentFacets(count map[string]int) []model.EnvironmentFacet {
	out := make([]model.EnvironmentFacet, 0, len(count))
	for name, n := range count {
		out = append(out, model.EnvironmentFacet{Name: name, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Name == "") != (b.Name == "") {
			return b.Name == ""
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Name < b.Name
	})
	return out
}

func serviceRow(ns, name string, a *apm.APMService, ts *cluster.APMServiceTimeSeries, pods *model.ServicePods, risk *aiops.EntityRisk) model.ServiceRow {
	row := model.ServiceRow{
		Name: name, Namespace: ns, Pods: pods, AlsoServices: []string{},
		Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}},
		Status: ServiceStatus(risk),
	}
	if a != nil {
		row.Environment = a.Environment
		row.Traced, row.RPS, row.P50Ms, row.P95Ms, row.P99Ms = true, a.RPS, a.P50Ms, a.P95Ms, a.P99Ms
		if a.SpanCount > 0 {
			row.ErrorPct = round2((1 - a.SuccessRate) * 100)
		}
	}
	if ts != nil {
		pts := ts.Points
		if len(pts) > 60 {
			pts = pts[len(pts)-60:]
		}
		for _, p := range pts {
			row.Series.RPS = append(row.Series.RPS, p.RPS)
			row.Series.P95Ms = append(row.Series.P95Ms, p.P95Ms)
		}
	}
	return row
}

// servicePods 服务的 Pod 就绪数与总数（Pod 按 ClusterSnapshot.ResolveServiceEnv 认，与依赖图、运行时、剖析同一个规则；已结束的 Pod 不算）；对不上时为 nil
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

// untracedServices 没有链路数据的服务：带选择器、链路里没有的 K8s Service，按命名空间、名字排序。
// 链路里的服务按对应规则（ClusterSnapshot.ResolveServiceEnv）认到的 K8s 落点里、同一个工作负载的 K8s Service 算同一个服务，不另列
func untracedServices(snap *cluster.ClusterSnapshot) []*cluster.Service {
	traced := map[string]bool{}
	tracedWorkloads := map[string]bool{} // 命名空间/类型/名字
	if snap.OTel != nil {
		for _, a := range snap.OTel.APMServices {
			env := a.Environment
			t := snap.ResolveServiceEnv(a.Namespace, a.Name, &env)
			placed := t.K8sNamespace // 按 K8s 落点：链路服务的命名空间可以与 K8s 命名空间不同
			if placed == "" {
				placed = a.Namespace
			}
			traced[a.Namespace+"/"+a.Name], traced[placed+"/"+a.Name] = true, true
			if k := t.WorkloadKey(); k != "" {
				tracedWorkloads[placed+"/"+k] = true
			}
		}
	}
	var out []*cluster.Service
	for i := range snap.Services {
		s := &snap.Services[i]
		ns, name := s.Summary.Namespace, s.Summary.Name
		if !isK8sService(s) || traced[ns+"/"+name] {
			continue
		}
		if k := snap.ResolveService(ns, name).WorkloadKey(); k != "" && tracedWorkloads[ns+"/"+k] {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Summary.Namespace != out[j].Summary.Namespace {
			return out[i].Summary.Namespace < out[j].Summary.Namespace
		}
		return out[i].Summary.Name < out[j].Summary.Name
	})
	return out
}

// serviceGroup 背后是同一个工作负载的几个 K8s Service：name 是这一行用的名字，also 是其余的（按名字排）
type serviceGroup struct {
	namespace, name string
	also            []string
}

// groupByWorkload 按 ResolveService 认到的工作负载把 Service 并组（选择器 → Pod → 工作负载，与服务列表其它地方同一个规则，
// ⛔ 不看名字后缀）；认不出工作负载的各自一组。一组的名字取与工作负载同名的那个，没有时取名字排第一的；按命名空间、名字排
func groupByWorkload(snap *cluster.ClusterSnapshot, services []*cluster.Service) []serviceGroup {
	type acc struct {
		workload string
		names    []string
	}
	var groups []*acc
	byKey := map[string]*acc{}
	for _, svc := range services {
		ns, name := svc.Summary.Namespace, svc.Summary.Name
		t := snap.ResolveService(ns, name)
		key := t.WorkloadKey()
		if key == "" {
			groups = append(groups, &acc{names: []string{ns + "/" + name}})
			continue
		}
		if g, ok := byKey[ns+"/"+key]; ok {
			g.names = append(g.names, ns+"/"+name)
			continue
		}
		g := &acc{workload: ns + "/" + t.Workload, names: []string{ns + "/" + name}}
		byKey[ns+"/"+key] = g
		groups = append(groups, g)
	}
	out := make([]serviceGroup, 0, len(groups))
	for _, g := range groups {
		sort.Strings(g.names)
		main := g.names[0]
		for _, n := range g.names {
			if n == g.workload {
				main = n
			}
		}
		ns, name, _ := strings.Cut(main, "/")
		sg := serviceGroup{namespace: ns, name: name, also: []string{}}
		for _, n := range g.names {
			if n != main {
				_, other, _ := strings.Cut(n, "/")
				sg.also = append(sg.also, other)
			}
		}
		out = append(out, sg)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].namespace != out[j].namespace {
			return out[i].namespace < out[j].namespace
		}
		return out[i].name < out[j].name
	})
	return out
}

// ServiceStatus 服务的状态：中风险及以上时，自己有异常信号的是 slow，只有传播来的风险是 affected；没有风险数据为 unknown
func ServiceStatus(risk *aiops.EntityRisk) model.ViewStatus {
	if risk == nil {
		return model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
	}
	var tone model.Tone
	switch risk.RiskLevel {
	case "critical", "high":
		tone = model.ToneCrit
	case "medium":
		tone = model.ToneWarn
	default:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	if len(risk.Signals) > 0 {
		return model.ViewStatus{Tone: tone, Code: model.ServiceSlow}
	}
	return model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// traceLookup 这个集群的 K8s Service 在链路里的名字（ClusterSnapshot.TracedService）；没有快照时一律当作没有链路数据
func (q *ServicesQuery) traceLookup(clusterID string) func(namespace, name string) (string, bool) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return func(string, string) (string, bool) { return "", false }
	}
	return snap.TracedService
}

// ServicePageRef 服务页认的名字（namespace/name）：K8s Service 与链路里的服务按对应规则是同一个时给链路服务的命名空间与名字
// （ClusterSnapshot.TracedIdentityOf，按 K8s 落点反查），没有快照或对不上时原样
func (q *ServicesQuery) ServicePageRef(_ context.Context, clusterID, ref string) string {
	ns, name, ok := strings.Cut(ref, "/")
	if !ok {
		return ref
	}
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return ref
	}
	if id, ok := snap.TracedIdentityOf(ns, name); ok {
		return id.Namespace + "/" + id.Name // 链路服务的命名空间可以与 K8s Service 的不同（按 K8s 落点反查）
	}
	return ref
}

// serviceK8sRef 对应规则认到的 K8s 对象；认不出（第 4 步）时为 nil
func serviceK8sRef(t cluster.ServiceTarget) *model.ServiceK8sRef {
	if t.Basis == "" {
		return nil
	}
	return &model.ServiceK8sRef{Namespace: t.K8sNamespace, Kind: t.Kind, Workload: t.Workload, Basis: t.Basis}
}
