// atlhyper_master_v2/service/query/services.go
// 新界面的服务列表：链路数据里的服务 + 最近 1 小时的曲线 + 同名 Service 后面的 Pod + AIOps 风险给出的状态，按影响排序
package query

import (
	"context"
	"math"
	"sort"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ServicesQuery 服务列表（满足 service.QueryServices）
type ServicesQuery struct {
	store       datahub.Store
	aiopsEngine aiops.Engine
}

// NewServicesQuery 创建服务列表查询；aiopsEngine 为 nil 时状态都是 unknown
func NewServicesQuery(store datahub.Store, aiopsEngine aiops.Engine) *ServicesQuery {
	return &ServicesQuery{store: store, aiopsEngine: aiopsEngine}
}

// ListServiceRows 服务列表；集群还没有快照时返回 (nil, nil)，有快照但没有链路数据时是空列表（没有数据 ≠ 取数失败）
func (q *ServicesQuery) ListServiceRows(ctx context.Context, clusterID string) (*model.ServiceListView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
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
	return serviceListView(snap, risks), nil
}

func serviceListView(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *model.ServiceListView {
	series := map[string]*cluster.APMServiceTimeSeries{}
	for i := range snap.OTel.APMTimeSeries {
		ts := &snap.OTel.APMTimeSeries[i]
		series[ts.Namespace+"/"+ts.ServiceName] = ts
	}
	k8sSvc := map[string]*cluster.Service{}
	for i := range snap.Services {
		s := &snap.Services[i]
		k8sSvc[s.Summary.Namespace+"/"+s.Summary.Name] = s
	}

	type ranked struct {
		row  model.ServiceRow
		risk float64
	}
	rows := make([]ranked, 0, len(snap.OTel.APMServices))
	nsCount := map[string]int{}
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		key := a.Namespace + "/" + a.Name
		risk := risks[aiops.EntityKey(a.Namespace, "service", a.Name)]
		row := serviceRow(a, series[key], k8sSvc[key], risk)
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

	out := &model.ServiceListView{Items: make([]model.ServiceRow, len(rows)), Facets: model.ServiceFacets{Namespaces: []model.NamespaceFacet{}}}
	for i := range rows {
		out.Items[i] = rows[i].row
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

func serviceRow(a *apm.APMService, ts *cluster.APMServiceTimeSeries, svc *cluster.Service, risk *aiops.EntityRisk) model.ServiceRow {
	row := model.ServiceRow{
		Name: a.Name, Namespace: a.Namespace, RPS: a.RPS,
		ErrorPct: round2((1 - a.SuccessRate) * 100), P50Ms: a.P50Ms, P95Ms: a.P95Ms, P99Ms: a.P99Ms,
		Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}},
		Status: ServiceStatus(risk),
	}
	if a.SpanCount == 0 {
		row.ErrorPct = 0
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
	if svc != nil {
		row.Pods = convert.ServicePods(svc.Backends)
	}
	return row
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
