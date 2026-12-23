package tools

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/podmetrics"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var log = logger.Module("AITools")

// 一次回答最多列几个引用、几个按钮
const (
	maxChatRefs    = 6
	maxChatActions = 4
)

// IncidentDetailReader 事件现在的状态（AIOps 引擎满足）
type IncidentDetailReader interface {
	GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
}

// ProposedPlanChecker 一起事件有没有待批准的方案（方案服务满足）
type ProposedPlanChecker interface {
	HasProposed(ctx context.Context, clusterID, incidentID string) (bool, error)
}

// PodSeriesReader Pod 的资源曲线（podmetrics 满足）
type PodSeriesReader interface {
	PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error)
}

// RefResolver 回答结束时把引用过的对象取成「现在的值 + 最近的曲线」，并按规则给「你还可以」的按钮。
// 数据多来自内存里的快照与库；Pod 的内存曲线经 Agent 取（取不到时卡片退回状态与重启次数）。
// 看不到某类数据的人不列那一类（与网关上同一份数据的权限一致）
type RefResolver struct {
	snaps     SnapshotReader
	incidents IncidentDetailReader // nil = 不列事件
	plans     ProposedPlanChecker  // nil = 不给「看方案并批准」
	pods      PodSeriesReader      // nil = Pod 卡片没有曲线
	now       func() time.Time
}

// NewRefResolver 创建引用解析器
func NewRefResolver(snaps SnapshotReader, incidents IncidentDetailReader, plans ProposedPlanChecker, pods PodSeriesReader) *RefResolver {
	return &RefResolver{snaps: snaps, incidents: incidents, plans: plans, pods: pods, now: time.Now}
}

// ResolveRefs 去重、按先后取前 maxChatRefs 个；取不到数据的对象不列
func (r *RefResolver) ResolveRefs(ctx context.Context, clusterID string, allow toolkit.PermissionCheck, refs []toolkit.Ref) model.ChatRefs {
	out := model.ChatRefs{Refs: []model.ChatRef{}, Actions: []model.ChatAction{}}
	if allow == nil {
		return out
	}
	var snap *cluster.ClusterSnapshot
	if r.snaps != nil {
		snap, _ = r.snaps.GetSnapshot(clusterID) // 没有快照时只列事件
	}
	seen := map[toolkit.Ref]bool{}
	subjects := map[string]model.ChatActionTarget{} // 事件编号 → 按钮上写的主体与开始时刻（取卡片时顺带记下，不再读一遍）
	for _, ref := range refs {
		if seen[ref] || len(out.Refs) >= maxChatRefs {
			continue
		}
		seen[ref] = true
		if ref.Kind == toolkit.RefIngress {
			// 一个写法可能对上几个域名（与 query_slo 同一条规则），每个域名一张
			if allow(toolkit.PermSLORead) && snap != nil {
				cards := ingressRefCards(snap, ref)
				out.Refs = append(out.Refs, cards[:min(len(cards), maxChatRefs-len(out.Refs))]...)
			}
			continue
		}
		if c, ok := r.resolveOne(ctx, clusterID, snap, allow, ref, subjects); ok {
			out.Refs = append(out.Refs, c)
		}
	}
	out.Actions = r.actionsFor(ctx, clusterID, out.Refs, subjects)
	return out
}

func (r *RefResolver) resolveOne(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot, allow toolkit.PermissionCheck, ref toolkit.Ref, subjects map[string]model.ChatActionTarget) (model.ChatRef, bool) {
	switch ref.Kind {
	case toolkit.RefService:
		if allow(PermAPMSummaryRead) && snap != nil {
			return serviceRefCard(snap, ref)
		}
	case toolkit.RefNode:
		if allow(PermMetricsRead) && snap != nil {
			return nodeRefCard(snap, ref)
		}
	case toolkit.RefPod:
		if allow(toolkit.PermClusterRead) && snap != nil {
			c, ok := podRefCard(snap, ref)
			if ok && allow(PermMetricsRead) {
				c = r.withPodMemory(ctx, clusterID, c)
			}
			return c, ok
		}
	case toolkit.RefDeployment:
		if allow(toolkit.PermClusterRead) && snap != nil {
			return deploymentRefCard(snap, ref)
		}
	case toolkit.RefIncident:
		if allow(toolkit.PermAIOpsRead) && r.incidents != nil {
			d, err := r.incidents.GetIncidentDetail(ctx, ref.Name)
			if err != nil {
				log.Warn("读引用的事件失败，不附它的卡片", "incident", ref.Name, "err", err)
			}
			if d != nil {
				subjects[ref.Name] = incidentActionTarget(&d.Incident)
				return model.ChatRef{Kind: ref.Kind, Name: ref.Name, Metric: model.ChatRefIncidentState,
					Status: string(d.State), Severity: d.Severity, Points: []float64{}}, true
			}
		}
	}
	return model.ChatRef{}, false
}

// ingressRefCards 入口卡片：按 query_slo 同一条规则（pickSLODomains）从快照的入口路由认出工具实际对上的域名，每个域名一张；
// 给的是域名时取它背后的全部后端，给的是服务的写法时只取对上的那些后端。对不上、或只给名字且不止一个命名空间里有时没有卡片
func ingressRefCards(snap *cluster.ClusterSnapshot, ref toolkit.Ref) []model.ChatRef {
	if snap.OTel == nil {
		return nil
	}
	picked, err := pickSLODomains(entryDomainsOf(snap), ref.Name)
	if err != nil || picked.ambiguous {
		return nil
	}
	namespace, name := backendQuery(ref.Name)
	var cards []model.ChatRef
	for _, dom := range picked.domains {
		backends := []string{}
		for _, s := range dom.Services {
			if picked.resolvedFrom == "" || backendMatches(s, ref.Name, namespace, name) {
				backends = append(backends, s.ServiceKey)
			}
		}
		cards = append(cards, ingressRefCard(snap, dom.Domain, backends))
	}
	return cards
}

// entryDomainsOf 快照里的入口路由整理成 query_slo 认入口用的形状（域名 → 后端；Agent 没带合并好的路由时从 Ingress 推，带上路由对象名）
func entryDomainsOf(snap *cluster.ClusterSnapshot) []model.DomainSLOResponseV2 {
	ingressOf := map[string]string{} // 域名 + 后端 → Ingress 名字（只在从 Ingress 推时）
	if len(snap.Routes) == 0 {
		for i := range snap.Ingresses {
			ing := &snap.Ingresses[i]
			for _, rule := range ing.Spec.Rules {
				for _, p := range rule.Paths {
					if p.Backend != nil && p.Backend.Service != nil {
						ingressOf[rule.Host+" "+ing.Summary.Namespace+"/"+p.Backend.Service.Name] = ing.Summary.Name
					}
				}
			}
		}
	}
	var out []model.DomainSLOResponseV2
	for _, r := range snap.EntryRoutes() {
		dom := model.DomainSLOResponseV2{Domain: r.Host}
		for _, b := range r.Backends {
			ns, svc, _ := strings.Cut(b, "/")
			dom.Services = append(dom.Services, model.ServiceSLO{ServiceKey: b, Namespace: ns, ServiceName: svc, IngressName: ingressOf[r.Host+" "+b]})
		}
		out = append(out, dom)
	}
	return out
}

// ingressRefCard 一个域名的错误率与最近的曲线：各后端每分钟的错误率按请求量（RPS）合成一条
func ingressRefCard(snap *cluster.ClusterSnapshot, host string, backends []string) model.ChatRef {
	type acc struct{ errs, rps float64 }
	byMinute := map[time.Time]*acc{}
	for i := range snap.OTel.SLOTimeSeries {
		ts := &snap.OTel.SLOTimeSeries[i]
		if !slices.Contains(backends, ts.ServiceName) {
			continue
		}
		for _, p := range ts.Points {
			a := byMinute[p.Timestamp]
			if a == nil {
				a = &acc{}
				byMinute[p.Timestamp] = a
			}
			a.errs += p.ErrorRate * p.RPS
			a.rps += p.RPS
		}
	}
	minutes := make([]time.Time, 0, len(byMinute))
	for at := range byMinute {
		minutes = append(minutes, at)
	}
	sort.Slice(minutes, func(i, j int) bool { return minutes[i].Before(minutes[j]) })
	points := make([]float64, 0, len(minutes))
	for _, at := range minutes {
		a := byMinute[at]
		if a.rps > 0 {
			points = append(points, a.errs/a.rps)
		} else {
			points = append(points, 0) // 这一分钟没有请求：没有出错
		}
	}
	card := model.ChatRef{Kind: toolkit.RefIngress, Name: host, Metric: model.ChatRefIngressErrors, Unit: "percent", Points: []float64{}}
	if len(points) == 0 {
		return card
	}
	return withSeries(card, points)
}

// serviceRefCard P95 与最近的曲线（快照里每分钟的预聚合；只给了服务名时命名空间从这里认）
func serviceRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	if snap.OTel == nil {
		return model.ChatRef{}, false
	}
	for _, s := range snap.OTel.APMTimeSeries {
		if s.ServiceName != ref.Name || (ref.Namespace != "" && s.Namespace != ref.Namespace) || len(s.Points) == 0 {
			continue
		}
		points := make([]float64, 0, len(s.Points))
		for _, pt := range s.Points {
			points = append(points, pt.P95Ms)
		}
		return withSeries(model.ChatRef{Kind: ref.Kind, Namespace: s.Namespace, Name: ref.Name, Metric: model.ChatRefServiceP95, Unit: "ms"}, points), true
	}
	return model.ChatRef{}, false
}

func nodeRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	if snap.OTel == nil {
		return model.ChatRef{}, false
	}
	for _, s := range snap.OTel.NodeMetricsSeries {
		if s.NodeName != ref.Name || len(s.Points) == 0 {
			continue
		}
		points := make([]float64, 0, len(s.Points))
		for _, pt := range s.Points {
			points = append(points, pt.MemPct)
		}
		return withSeries(model.ChatRef{Kind: ref.Kind, Name: ref.Name, Metric: model.ChatRefNodeMemory, Unit: "percent"}, points), true
	}
	return model.ChatRef{}, false
}

// podRefCard 原因（没有时 phase）与重启次数；曲线另由 withPodMemory 补
func podRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Name != ref.Name || p.Summary.Namespace != ref.Namespace {
			continue
		}
		status := p.Status.Reason
		if status == "" {
			status = p.Status.Phase
		}
		restarts := float64(p.Status.Restarts)
		return model.ChatRef{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, Metric: model.ChatRefPodStatus,
			Value: &restarts, Unit: "count", Status: status, Points: []float64{}}, true
	}
	return model.ChatRef{}, false
}

// withPodMemory 有最近半小时的内存数据时，卡片换成内存（有上限画占上限的百分比，否则字节），状态照样带上；
// 没有数据或取不到时原样返回（只少一条曲线，不影响回答）
func (r *RefResolver) withPodMemory(ctx context.Context, clusterID string, c model.ChatRef) model.ChatRef {
	if r.pods == nil {
		return c
	}
	now := r.now().UTC().Truncate(time.Minute)
	w := podmetrics.Window{From: now.Add(-time.Duration(model.ChatRefPoints) * time.Minute), To: now, Step: time.Minute}
	v, err := r.pods.PodSeries(ctx, clusterID, c.Namespace, c.Name, metrics.PodMetricMemory, w)
	if err != nil || v == nil || len(v.Points) == 0 {
		return c
	}
	points := make([]float64, 0, len(v.Points))
	for _, p := range v.Points {
		switch {
		case v.Limit == nil:
			points = append(points, p.Value)
		case p.LimitRatio != nil:
			points = append(points, *p.LimitRatio)
		}
	}
	if len(points) == 0 {
		return c
	}
	card := model.ChatRef{Kind: c.Kind, Namespace: c.Namespace, Name: c.Name, Metric: model.ChatRefPodMemory, Unit: model.PodUnitBytes, Status: c.Status}
	if v.Limit != nil {
		card.Unit = "percent"
	}
	return withSeries(card, points)
}

func deploymentRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		if d.Summary.Name != ref.Name || d.Summary.Namespace != ref.Namespace {
			continue
		}
		ready, want := float64(d.Summary.Ready), float64(d.Summary.Replicas)
		return model.ChatRef{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, Metric: model.ChatRefDeploymentReady,
			Value: &ready, Of: &want, Unit: "count", Points: []float64{}}, true
	}
	return model.ChatRef{}, false
}

// withSeries 取最后 ChatRefPoints 个点，现在的值是最后一个点
func withSeries(c model.ChatRef, points []float64) model.ChatRef {
	if len(points) > model.ChatRefPoints {
		points = points[len(points)-model.ChatRefPoints:]
	}
	last := points[len(points)-1]
	c.Value, c.Points = &last, points
	return c
}

// actionsFor 「你还可以」：引用了事件 → 有等批准的方案时「看方案并批准」，否则「看故障链」（方案没读到时另写明），按钮带事件的主体与开始时刻。
// 只按引用的种类配，不看问题或回答的文字；查过的 Deployment 不配「调副本数」（看不出与副本有关时宁可不给）。
// 能不能点（权限）由前端按代码判断
func (r *RefResolver) actionsFor(ctx context.Context, clusterID string, refs []model.ChatRef, subjects map[string]model.ChatActionTarget) []model.ChatAction {
	out := []model.ChatAction{}
	for _, c := range refs {
		if len(out) >= maxChatActions {
			break
		}
		if c.Kind != toolkit.RefIncident {
			continue
		}
		action := model.ChatAction{Code: model.ChatActionViewChain, Target: subjects[c.Name]}
		if r.plans != nil {
			switch proposed, err := r.plans.HasProposed(ctx, clusterID, c.Name); {
			case err != nil:
				log.Warn("查事件有没有待批准的方案失败，按钮写明没读到", "incident", c.Name, "err", err)
				action.PlansUnread = true
			case proposed:
				action.Code = model.ChatActionReviewPlan
			}
		}
		action.Target.Kind, action.Target.Ref = c.Kind, c.Name
		out = append(out, action)
	}
	return out
}

// incidentActionTarget 按钮上写的事件主体（"ns/name"，集群级对象只有名字）与开始时刻
func incidentActionTarget(inc *aiops.Incident) model.ChatActionTarget {
	name := inc.SubjectName
	if inc.SubjectNamespace != "" {
		name = inc.SubjectNamespace + "/" + inc.SubjectName
	}
	at := ""
	if !inc.StartedAt.IsZero() {
		at = inc.StartedAt.UTC().Format(time.RFC3339)
	}
	return model.ChatActionTarget{Name: name, At: at}
}
