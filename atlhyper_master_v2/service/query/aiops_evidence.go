package query

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/slo"
)

// 故障链一环的证据在快照之外要的几样数：按环的类型经各来源取，交给 chain 的纯函数排出各节。
// 某一样取不到时那一节写「查询出错」（原因记日志），不让整份证据失败

// ProbeHostReader 一个域名最近几次探测与证书（probes.Service 满足）
type ProbeHostReader interface {
	ProbeHost(ctx context.Context, clusterID, host string) (*model.ProbeHostEvidence, error)
}

// EvidenceAgentReader 经 Agent 取的接口统计、数据库语句统计、日志（chainsource.AgentEvidenceReader 满足）
type EvidenceAgentReader interface {
	Operations(ctx context.Context, clusterID string, from, to time.Time) ([]apm.OperationStats, error)
	DBStats(ctx context.Context, clusterID, namespace, service string, from, to time.Time) ([]apm.DBOperationStats, error)
	Logs(ctx context.Context, clusterID, namespace, service string, from, to time.Time, limit int) ([]logmodel.Entry, error)
}

// ProfileLister 一个服务的剖析，最近的在前（profiles.Service 满足）
type ProfileLister interface {
	List(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileList, error)
}

// PlanProfileReader 方案抓到的剖析（按要求者 plan:<方案编号>；profiles.Service 满足）；没有时为 nil
type PlanProfileReader interface {
	ByRequester(ctx context.Context, requestedBy string) (*model.Profile, error)
}

// RightsizingReader 容量页「申请的和实际用的」（capacity.Service 满足）
type RightsizingReader interface {
	Rightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error)
}

// hardwareReader 各节点的硬件判定（OTelQuery 满足）
type hardwareReader interface {
	GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error)
}

// EvidenceSources 故障链证据的各来源；都可选，没接上的那一类环只有快照里的几节
type EvidenceSources struct {
	ProbeHosts  ProbeHostReader
	Agent       EvidenceAgentReader
	Profiles    ProfileLister
	Rightsizing RightsizingReader
	// Errors 这起事件挂着哪几种错误（调查的上下文用同一处）
	Errors IncidentErrorReader
	// PlanProfiles 这起事件抓剖析的方案抓到的剖析（服务 / 运行时一环「这起事件抓的剖析」）
	PlanProfiles PlanProfileReader
}

// chainSpan 故障链时间轴的起止（终点含最后一格）
func chainSpan(c *model.IncidentChain) (from, to time.Time, ok bool) {
	from, err1 := time.Parse(time.RFC3339, c.Window.From)
	last, err2 := time.Parse(time.RFC3339, c.Window.To)
	if err1 != nil || err2 != nil {
		return time.Time{}, time.Time{}, false
	}
	return from, last.Add(time.Duration(c.Window.StepSeconds) * time.Second), true
}

// earliestOnset 链上最早出问题的那一格的时刻（依赖一环「同一时刻的日志」围着它取）；没有起点时取时间轴起点
func earliestOnset(c *model.IncidentChain, from time.Time) time.Time {
	first := -1
	for _, l := range c.Lanes {
		if l.OnsetIndex != nil && (first < 0 || *l.OnsetIndex < first) {
			first = *l.OnsetIndex
		}
	}
	if first < 0 || first >= len(c.Timestamps) {
		return from
	}
	t, err := time.Parse(time.RFC3339, c.Timestamps[first])
	if err != nil {
		return from
	}
	return t
}

// moreEvidence 按环的类型补快照之外的几节（外部一环同时换上按探测判的「为什么」）
func (q *AIOpsQuery) moreEvidence(ctx context.Context, ev *model.LaneEvidence, c *model.IncidentChain, lane *model.ChainLane, snap *cluster.ClusterSnapshot, clusterID string, now time.Time, access model.EvidenceAccess) {
	from, to, ok := chainSpan(c)
	if !ok {
		return
	}
	warn := func(what string, err error) {
		if err != nil {
			chainLog.Warn("取证据失败，这一节写查询出错", "what", what, "lane", lane.Entity.Key, "err", err)
		}
	}
	src := q.evidence
	switch lane.Type {
	case "external":
		if src.ProbeHosts == nil {
			return
		}
		probe, err := src.ProbeHosts.ProbeHost(ctx, clusterID, lane.Entity.Host)
		warn("probe_host", err)
		var win chain.ProbeWindow
		if q.probeSeries != nil {
			var werr error
			win, werr = chain.ExternalWindow(ctx, q.probeSeries, clusterID, lane.Entity.Host, c, now)
			warn("probe_window", werr)
		}
		ev.Sections = append(ev.Sections, chain.ExternalSections(probe, err, win)...)
		ev.Why = chain.ExternalWhy(lane, win)
	case "ingress":
		window, _ := slo.WindowFor(now.Sub(from), true)
		var ing *slo.IngressSLO
		if snap != nil && snap.OTel != nil {
			list := snap.OTel.SLOIngress
			if w, ok := snap.OTel.SLOWindows[window]; ok && w != nil {
				list = w.Current
			}
			key := slo.ServiceKey(lane.Entity.Namespace, lane.Entity.Name)
			for i := range list {
				if list[i].ServiceKey == key {
					ing = &list[i]
				}
			}
		}
		var ops []apm.OperationStats
		var err error
		if src.Agent != nil {
			ops, err = src.Agent.Operations(ctx, clusterID, from, to)
			warn("operations", err)
		}
		// 只取入口转给的那个服务的接口（两个命名空间里同名的服务各算各的；旧版 Agent 的行不带命名空间，按服务名认）
		traced, scope := tracedScope(snap, lane.Entity.Namespace, lane.Entity.Name, "")
		ops = apm.OperationsOf(ops, traced, scope)
		ev.Sections = append(ev.Sections, chain.IngressSections(ing, slo.WindowDuration(window), ops, err, traced, from, to)...)
	case "runtime":
		var data *apm.RuntimeData
		var err error
		if q.runtime != nil {
			data, err = q.runtime.ServiceRuntime(ctx, clusterID, lane.Entity.Namespace, lane.Entity.Name, from, to)
			warn("runtime", err)
		}
		ev.Sections = append(ev.Sections, chain.RuntimeSection(data, err), q.latestProfile(ctx, clusterID, lane, access))
		if sec, ok := q.incidentProfile(ctx, clusterID, c.IncidentID, lane, access); ok {
			ev.Sections = append(ev.Sections, sec)
		}
	case "service":
		if sec, ok := q.incidentProfile(ctx, clusterID, c.IncidentID, lane, access); ok {
			ev.Sections = append(ev.Sections, sec)
		}
	case "dependency":
		ev.Sections = append(ev.Sections, q.dependencyEvidence(ctx, c, lane, snap, clusterID, from, to, access, warn)...)
	case "pod":
		ev.Sections = append(ev.Sections, q.podMemoryEvidence(ctx, c, lane, snap, clusterID, warn))
	case "node":
		var h *model.HardwareHealthResponse
		var err error
		if q.hardware != nil {
			h, err = q.hardware.GetHardwareHealth(ctx, clusterID)
			warn("hardware", err)
		}
		ev.Sections = append(ev.Sections, chain.HardwareSection(lane.Entity.Name, h, err))
	}
}

// tracedScope 证据里按服务取接口统计时，这个服务在链路里叫什么、取哪个范围：K8s Service（入口一环）按 K8s 落点反查成
// 链路里的服务身份（服务的命名空间可以与 K8s 命名空间不同，TracedIdentityOf）；env 是键里带的环境（依赖一环），
// 没带时用反查认出的环境；都没有时不分环境（与以前一样）。快照读不到、反查不到时原样
func tracedScope(snap *cluster.ClusterSnapshot, namespace, name, env string) (string, apm.ServiceScope) {
	if snap != nil {
		if id, ok := serviceresolve.Of(snap).TracedIdentityOf(namespace, name); ok {
			namespace, name = id.Namespace, id.Name
			if env == "" {
				env = id.Env
			}
		}
	}
	scope := apm.ServiceScope{Namespace: namespace}
	if env != "" {
		scope.Env = &env
	}
	return name, scope
}

// latestProfile 运行时一环：最近一次剖析；没有 profiles.read 时不取
func (q *AIOpsQuery) latestProfile(ctx context.Context, clusterID string, lane *model.ChainLane, access model.EvidenceAccess) model.EvidenceSection {
	allowed := access.Allowed(model.EvidencePermProfiles)
	if !allowed || q.evidence.Profiles == nil {
		return chain.ProfileSection(nil, nil, allowed)
	}
	var env *string // 键里带了环境时只列这个环境的（与不知道环境的旧剖析）；不带时与以前一样不分环境
	if lane.Entity.Environment != "" {
		env = &lane.Entity.Environment
	}
	list, err := q.evidence.Profiles.List(ctx, clusterID, lane.Entity.Namespace, lane.Entity.Name, env)
	if err != nil {
		chainLog.Warn("取证据失败，这一节写查询出错", "what", "profiles", "lane", lane.Entity.Key, "err", err)
		return chain.ProfileSection(nil, err, true)
	}
	if list == nil || len(list.Items) == 0 {
		return chain.ProfileSection(nil, nil, true)
	}
	return chain.ProfileSection(&list.Items[0], nil, true)
}

// incidentProfile 服务 / 运行时一环：这起事件为这个服务（同一集群、服务命名空间与环境）抓的剖析（抓剖析的方案抓到的最近一次）；没有这样的方案时不出这一节。
// 函数名属内容级：没有 profiles.read 时只给锁住的标题
func (q *AIOpsQuery) incidentProfile(ctx context.Context, clusterID, incidentID string, lane *model.ChainLane, access model.EvidenceAccess) (model.EvidenceSection, bool) {
	if q.plans == nil || q.evidence.PlanProfiles == nil {
		return model.EvidenceSection{}, false
	}
	rows, err := q.plans.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, IncidentIDs: []string{incidentID}, Statuses: []string{model.PlanSucceeded}})
	if err != nil {
		chainLog.Warn("取证据失败，这一节写查询出错", "what", "incident_profile_plans", "lane", lane.Entity.Key, "err", err)
		return chain.IncidentProfileSection(nil, err, true), true
	}
	// 同一服务抓过几次（复发后另建不了，但保险起见）取最近完成的；记了环境的优先于没记的
	var latest *database.ActionPlan
	var latestExact bool
	for _, r := range rows {
		var change model.PlanChange
		if r.Source != model.PlanSourceProfileSuggestion || json.Unmarshal([]byte(r.ChangeJSON), &change) != nil {
			continue
		}
		ours, exact := profilesLane(change, lane.Entity)
		if ours && (latest == nil || (exact && !latestExact) || (exact == latestExact && r.UpdatedAt.After(latest.UpdatedAt))) {
			latest, latestExact = r, exact
		}
	}
	if latest == nil {
		return model.EvidenceSection{}, false
	}
	planID := latest.ID
	if !access.Allowed(model.EvidencePermProfiles) {
		return chain.IncidentProfileSection(nil, nil, false), true
	}
	p, err := q.evidence.PlanProfiles.ByRequester(ctx, "plan:"+planID)
	if err != nil {
		chainLog.Warn("取证据失败，这一节写查询出错", "what", "incident_profile", "lane", lane.Entity.Key, "err", err)
	}
	return chain.IncidentProfileSection(p, err, true), true
}

// profilesLane 抓剖析的改动抓的是不是这一行的服务：按服务自己的命名空间与环境认（⛔ 不按 K8s 命名空间，两者可以不同）；
// 行没带环境时不分环境，改动没记环境（改版前建的）时算、但 exact 为假（有记了环境的那一份时用那一份）
func profilesLane(c model.PlanChange, lane model.ChainEntity) (ours, exact bool) {
	ns, env := c.ProfileService()
	if c.Service != lane.Name || ns != lane.Namespace {
		return false, false
	}
	switch {
	case lane.Environment == "":
		return true, true
	case env == nil:
		return true, false
	}
	return *env == lane.Environment, true
}

// dependencyEvidence 依赖一环：慢的调用（数据库语句按调用方取、服务接口按下游取）、调用方在最早起点前后的日志（要 logs.read）
func (q *AIOpsQuery) dependencyEvidence(ctx context.Context, c *model.IncidentChain, lane *model.ChainLane, snap *cluster.ClusterSnapshot, clusterID string, from, to time.Time, access model.EvidenceAccess, warn func(string, error)) []model.EvidenceSection {
	var out []model.EvidenceSection
	viaNS, viaName := splitVia(lane.Via)
	agent := q.evidence.Agent
	if agent != nil {
		var db []apm.DBOperationStats
		var ops []apm.OperationStats
		var err error
		switch lane.Entity.Kind {
		case "database":
			db, err = agent.DBStats(ctx, clusterID, viaNS, viaName, from, to)
		case "service":
			ops, err = agent.Operations(ctx, clusterID, from, to)
		}
		warn("slow_calls", err)
		traced, scope := tracedScope(snap, lane.Entity.Namespace, lane.Entity.Name, lane.Entity.Environment)
		if sec, ok := chain.SlowCallsSection(lane, db, ops, err, traced, scope); ok {
			out = append(out, sec)
		}
	}
	allowed := access.Allowed(model.EvidencePermLogs)
	if !allowed || agent == nil {
		return append(out, chain.LogsSection(nil, nil, allowed))
	}
	at := earliestOnset(c, from)
	logs, err := agent.Logs(ctx, clusterID, viaNS, viaName, at.Add(-chain.LogsBeforeOnset), at.Add(chain.LogsAfterOnset), chain.MaxOnsetLogs)
	warn("logs", err)
	return append(out, chain.LogsSection(logs, err, true))
}

// splitVia 依赖行的调用方（拓扑节点 Id，apm.ServiceNodeID）拆出命名空间与服务名（不含环境）
func splitVia(via string) (namespace, name string) {
	ns, name, _, ok := apm.ParseServiceNodeID(via)
	if !ok {
		return "", via
	}
	return ns, name
}

// podMemoryEvidence Pod 一环：被终止时的值（与这一行同一份 Pod 曲线）、容量模块对它所属工作负载的估算
func (q *AIOpsQuery) podMemoryEvidence(ctx context.Context, c *model.IncidentChain, lane *model.ChainLane, snap *cluster.ClusterSnapshot, clusterID string, warn func(string, error)) model.EvidenceSection {
	var view *model.PodSeriesView
	var viewErr error
	if chain.PodKilled(lane) { // 只有被终止过才要「被终止时的值」：点一环通常不再取 Pod 曲线
		view, viewErr = chain.PodMemorySeries(ctx, q.podSeries, clusterID, lane, c)
		warn("pod_series", viewErr)
	}
	var item *model.RightsizingItem
	var itemErr error
	if q.evidence.Rightsizing != nil && snap != nil {
		if kind, name := serviceresolve.Of(snap).PodWorkload(lane.Entity.Namespace, lane.Entity.Name); name != "" {
			var rs *model.CapacityRightsizing
			if rs, itemErr = q.evidence.Rightsizing.Rightsizing(ctx, clusterID); itemErr == nil && rs != nil {
				for i := range rs.Items {
					if w := rs.Items[i].Workload; w.Kind == kind && w.Namespace == lane.Entity.Namespace && w.Name == name {
						item = &rs.Items[i]
					}
				}
			}
			warn("rightsizing", itemErr)
		}
	}
	return chain.PodMemorySection(lane, c.Timestamps, view, viewErr, item, itemErr)
}
