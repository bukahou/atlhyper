package tools

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
	slomodel "AtlHyper/model_v3/slo"
)

// questionFixture 推荐问题回归测试的夹具：页面接口返回的那一份（工具读同一个函数）
type questionFixture struct {
	slo            *model.SLODomainsResponseV2
	sloErrors      *model.SLODomainErrorsResponse
	sloErrorsAsked []string // 问过的「域名 窗口」
	service        *model.ServiceDetailView
	incidents      []*aiops.Incident
	investigations map[string]*model.IncidentInvestigation
	errors         *model.ErrorGroupList
	capacity       *model.CapacityForecastList
	throttled      model.ThrottledRanking
	hours          aiops.ServiceHourReader
	nodes          []model.NodeMetricsView
	overview       *model.ClusterOverview
	snapshot       *cluster.ClusterSnapshot
	// conditionTarget 事件详情里条件盯的对象
	conditionTarget *model.ConditionTargetView
	// incidentDetail 事件详情另给的证据与时间线（按编号对上时用它）
	incidentDetail *aiops.IncidentDetail
}

func f64(v float64) *float64 { return &v }

func newQuestionFixture() *questionFixture {
	started := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	f := &questionFixture{
		throttled: model.ThrottledRanking{ComputedAt: "2026-12-05T06:00:00Z", Total: 1, Items: []model.ThrottledContainer{
			{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Container: "app", Limit: "200m", Pct: 41, Minutes: 300, Pod: "checkout-7d9f-aaaaa"}}},
		slo: &model.SLODomainsResponseV2{
			Window: "24h",
			Domains: []model.DomainSLOResponseV2{
				{Domain: "shop.example.com", Status: "critical", TargetWindowCollected: true,
					Target:               &model.SLOTargetSpec{Availability: 99, P95Latency: 300, WindowDays: 7},
					TargetSummary:        &model.SLOMetrics{Availability: 93.86, P95Latency: 120, P99Latency: 410, ErrorRate: 6.14, TotalRequests: 9352, GoodRequests: 8778, BadRequests: 574},
					Budget:               &model.SLOBudget{RemainingPct: -100, AllowedEvents: 92, ConsumedEvents: 574},
					ErrorBudgetRemaining: f64(-100),
					Services: []model.ServiceSLO{{ServiceKey: "shop/gateway", ServiceName: "gateway", Namespace: "shop", Status: "critical",
						TargetSummary: &model.SLOMetrics{Availability: 93.86, P95Latency: 120, TotalRequests: 9352, BadRequests: 574}}}},
				{Domain: "api.example.com", Status: "healthy", TargetWindowCollected: true,
					Target:               &model.SLOTargetSpec{Availability: 99, P95Latency: 300, WindowDays: 7},
					TargetSummary:        &model.SLOMetrics{Availability: 99.6, P95Latency: 80, TotalRequests: 50000, GoodRequests: 49800, BadRequests: 200},
					Budget:               &model.SLOBudget{RemainingPct: 60, AllowedEvents: 500, ConsumedEvents: 200},
					ErrorBudgetRemaining: f64(60)},
			},
			Summary: model.SLOSummary{Total: 2, Judged: 2, Passing: 1, CriticalCount: 1, HealthyCount: 1, WindowDays: 7,
				TightestBudget: &model.SLOHostValue{Host: "shop.example.com", Value: -100}},
		},
		service: &model.ServiceDetailView{
			Service:    model.ServiceRow{Name: "gateway", Namespace: "shop", Traced: true, RPS: 3.2, ErrorPct: 0.4, P50Ms: 21, P95Ms: 57, P99Ms: 140},
			Workload:   &model.ServiceWorkload{Kind: "deployment", Name: "gateway-v2", Ready: 2, Desired: 2},
			Operations: []model.ServiceOperation{{Name: "POST /api/auth/login", RPS: 0.1, P95Ms: 237}, {Name: "GET /api/v2/browse", RPS: 2, P95Ms: 40}},
			Callees:    []model.ServiceCall{{Name: "media", Namespace: "shop", Type: "service", RPS: 2, AvgMs: 18, TimeSharePct: 58}},
		},
		incidents: []*aiops.Incident{
			{ID: "inc-0000000000000001", ClusterID: "c1", State: aiops.StateRecovery, Severity: "high", Subject: "shop/deployment/sandbox",
				SubjectType: "deployment", SubjectNamespace: "shop", SubjectName: "sandbox", PeakRisk: 0.9, StartedAt: started,
				OwnerStatus: aiops.OwnerPlanRecovered, PlanRecovery: &aiops.IncidentPlanRecovery{Plans: 1, ApprovedBy: []string{"alice"}}},
			{ID: "inc-0000000000000002", ClusterID: "c1", State: aiops.StateRecovery, Severity: "medium", Subject: "shop/deployment/web",
				SubjectType: "deployment", SubjectNamespace: "shop", SubjectName: "web", PeakRisk: 0.9, StartedAt: started.Add(time.Hour),
				OwnerStatus: aiops.OwnerSelfRecovered},
		},
		investigations: map[string]*model.IncidentInvestigation{
			"inc-0000000000000001": {Status: "done", Structured: true, Findings: model.InvestigationFindings{
				RootCause: model.InvestigationRoot{Statement: "内存上限 16Mi 太小，容器被内存超限终止"}, Confidence: 0.8}},
			"inc-0000000000000002": {Status: "done", Structured: true, Findings: model.InvestigationFindings{
				RootCause: model.InvestigationRoot{Statement: "依赖的数据库连接数打满"}, Confidence: 0.8}},
		},
		errors: &model.ErrorGroupList{
			From: "2026-12-04T13:00:00Z", To: "2026-12-05T13:00:00Z", StepSeconds: 3600,
			Summary: model.ErrorGroupSummary{Kinds: 2, Occurrences: 1065, TopService: "gateway", TopServiceCount: 1065, TopServicePct: 100},
			Items: []model.ErrorGroupItem{
				{Fingerprint: "0123456789abcdef", Service: "gateway", Namespace: "shop", Call: true, Method: "POST",
					Operation: "POST /history.v1.HistoryService/GetProgress", Peer: "history.shop.svc:9003", StatusCode: 404, Count: 1032, State: "new",
					Series: []int64{}, FirstSeen: "2026-12-04T14:00:00Z", LastSeen: "2026-12-05T09:54:00Z", SampleMessage: "not found"},
				{Fingerprint: "fedcba9876543210", Service: "gateway", Namespace: "shop", Operation: "GET /api/tracks/{id}", StatusCode: 500,
					Count: 33, State: "ongoing", Series: []int64{}, FirstSeen: "2026-12-04T15:00:00Z", LastSeen: "2026-12-05T08:00:00Z"},
			},
		},
		capacity: &model.CapacityForecastList{
			ComputedAt: "2026-12-05T12:00:00Z", Params: model.DefaultCapacityParams(),
			Items: []model.CapacityForecast{
				{Key: "node_disk:node-1", Kind: model.CapacityKindNodeDisk, Subject: model.CapacitySubject{Name: "node-1"}, Mount: "/",
					NowPct: 52, FullPct: 90, WeeklyGrowthPct: f64(4.8), Days: 12, Eta: model.CapacityEta{State: model.CapacityEtaDays, Days: f64(55), Earliest: "2027-01-20", Latest: "2027-03-01"}},
				{Key: "volume:shop/data", Kind: model.CapacityKindVolume, Subject: model.CapacitySubject{Namespace: "shop", Name: "data"},
					NowPct: 30, FullPct: 100, WeeklyGrowthPct: f64(0), Days: 20, Eta: model.CapacityEta{State: model.CapacityEtaNever}},
				{Key: "node_memory:node-2", Kind: model.CapacityKindNodeMemory, Subject: model.CapacitySubject{Name: "node-2"},
					NowPct: 40, FullPct: 100, Days: 3, Eta: model.CapacityEta{State: model.CapacityEtaInsufficient}},
			},
			Summary: model.CapacitySummary{First: &model.CapacityFirst{Key: "node_disk:node-1", Days: 55}},
		},
		nodes: []model.NodeMetricsView{
			nodeView("node-4", 23, 46, 61, 58),
			nodeView("node-3", 30, 34, 40, 49),
		},
	}
	// 概览来自 K8s 的节点用量（另一个出处，与基础设施页不同）
	f.overview = &model.ClusterOverview{ClusterID: "c1",
		Nodes:     model.OverviewNodes{Usage: []model.OverviewNodeUsage{{Node: "node-3", MemUsage: 34.5}, {Node: "node-4", MemUsage: 31.5}}},
		Workloads: model.OverviewWorkloads{PeakStats: &model.PeakStats{PeakMem: 34.5, PeakMemNode: "node-3", HasData: true}}}
	ing := []slomodel.IngressSLO{
		{ServiceKey: "shop/gateway", DisplayName: "shop.example.com", TotalRequests: 9352, SuccessRate: 93.86, ErrorRate: 6.14, P99Ms: 410},
	}
	f.snapshot = &cluster.ClusterSnapshot{ClusterID: "c1", OTel: &cluster.OTelSnapshot{SLOIngress: ing,
		SLOWindows: map[string]*slomodel.SLOWindowData{"24h": {Current: ing}, "7d": {Current: ing}}}}
	return f
}

func nodeView(name string, cpu, mem, disk, temp float64) model.NodeMetricsView {
	primary := 0
	nm := metrics.NodeMetrics{NodeName: name, CPU: metrics.NodeCPU{UsagePct: cpu, Cores: 4},
		Memory:      metrics.NodeMemory{UsagePct: mem, TotalBytes: 16 << 30},
		Disks:       []metrics.NodeDisk{{MountPoint: "/", UsagePct: disk, TotalBytes: 256 << 30}},
		Temperature: metrics.NodeTemperature{CPUTempC: temp}}
	return model.NodeMetricsView{
		NodeMetrics: nm, Volumes: model.NodeVolumesOf(&nm, nil),
		PrimaryDiskIndex: &primary, Status: model.ViewStatus{Code: model.NodeStatusOK},
	}
}

// fixtureAIOps 引擎的只读查询（事件列表取夹具）
type fixtureAIOps struct{ incidents []*aiops.Incident }

func (f fixtureAIOps) GetClusterRisk(string) *aiops.ClusterRisk               { return nil }
func (f fixtureAIOps) GetEntityRisks(string, string, int) []*aiops.EntityRisk { return nil }
func (f fixtureAIOps) GetEntityRisk(string, string) *aiops.EntityRiskDetail   { return nil }
func (f fixtureAIOps) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return f.incidents, len(f.incidents), nil
}

// registry 按夹具装好的工具：页面那一份经页面接口同一个函数的接口交给工具
func (f *questionFixture) registry() *toolkit.Registry {
	reg := toolkit.NewRegistry()
	Register(reg, Deps{
		Overview:  fakeOverviewReader{overviews: map[string]*model.ClusterOverview{"c1": f.overview}},
		Snapshots: fakeSnaps{f.snapshot},
		SLORoutes: fakeSLORoutes{},
		AIOps:     fixtureAIOps{f.incidents},
		SLOView:   fixturePages{f},
		Errors:    &fixtureErrors{f: f},
		Capacity:  fixturePages{f},
		Nodes:     fixturePages{f},
		Services:  fixturePages{f}, ServiceHours: f.hours,
		Incidents: fixturePages{f},
		// 事件汇总与列表同一个夹具
		IncidentsOverview: fixturePages{f},
	})
	return reg
}

// fixturePages 页面接口用的那几个函数（返回夹具里页面的那一份）
type fixturePages struct{ f *questionFixture }

func (p fixturePages) GetSLODomains(context.Context, string, string, string) (*model.SLODomainsResponseV2, error) {
	return p.f.slo, nil
}
func (p fixturePages) GetSLODomainErrors(_ context.Context, _, host, window string) (*model.SLODomainErrorsResponse, error) {
	p.f.sloErrorsAsked = append(p.f.sloErrorsAsked, host+" "+window)
	if p.f.sloErrors == nil {
		return &model.SLODomainErrorsResponse{Host: host, Window: window, Buckets: []model.SLOErrorBucket{}, Peaks: []model.SLOErrorBucket{}, Backends: []model.SLOErrorBackend{}}, nil
	}
	return p.f.sloErrors, nil
}
func (p fixturePages) Throttled(context.Context, string) (*model.ThrottledRanking, error) {
	return &p.f.throttled, nil
}

func (p fixturePages) Forecasts(context.Context, string) (*model.CapacityForecastList, error) {
	return p.f.capacity, nil
}
func (p fixturePages) ListNodeMetricsViews(context.Context, string) ([]model.NodeMetricsView, error) {
	return p.f.nodes, nil
}
func (p fixturePages) GetInfraSummary(context.Context, string) (*model.InfraSummary, error) {
	return &model.InfraSummary{}, nil
}
func (p fixturePages) GetServiceDetail(_ context.Context, _, ns, name string, _ *model.APMWindow, _ *string) (*model.ServiceDetailView, error) {
	if ns != p.f.service.Service.Namespace || name != p.f.service.Service.Name {
		return nil, nil
	}
	return p.f.service, nil
}
func (p fixturePages) GetAIOpsIncidents(_ context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	out := fixtureIncidentsMatching(p.f.incidents, opts)
	total := len(out)
	if opts.Limit > 0 && len(out) > opts.Limit {
		out = out[:opts.Limit]
	}
	return out, total, nil
}

// fixtureIncidentsMatching 与查询层同一个口径：阶段、状态、计划内的筛选、主体命名空间在排除名单里的不算
func fixtureIncidentsMatching(all []*aiops.Incident, opts aiops.IncidentQueryOpts) []*aiops.Incident {
	var out []*aiops.Incident
	for _, inc := range all {
		active := inc.State == aiops.StateWarning || inc.State == aiops.StateIncident
		if (opts.Phase == aiops.PhaseActive && !active) || (opts.State != "" && string(inc.State) != opts.State) {
			continue
		}
		if (opts.Expected == aiops.ExpectedExclude && inc.IsExpected()) || (opts.Expected == aiops.ExpectedOnly && !inc.IsExpected()) {
			continue
		}
		if ns, _, _ := aiops.SplitEntityKey(inc.Subject); slices.Contains(opts.ExcludeSubjectNamespaces, ns) {
			continue
		}
		out = append(out, inc)
	}
	return out
}

// GetIncidentsOverviewExcluding 夹具的事件汇总：只数进行中的几起（与查询层同一个排除口径）
func (p fixturePages) GetIncidentsOverviewExcluding(_ context.Context, _ string, loc *time.Location, _ time.Time, exclude []string) (*model.IncidentsOverview, error) {
	active := fixtureIncidentsMatching(p.f.incidents, aiops.IncidentQueryOpts{Phase: aiops.PhaseActive, ExcludeSubjectNamespaces: exclude})
	out := &model.IncidentsOverview{TZ: loc.String(), Active: len(active), ActiveList: []model.ActiveIncidentRef{}, Recurring: []model.SubjectCount{}}
	for _, inc := range active {
		out.ActiveList = append(out.ActiveList, model.ActiveIncidentRef{ID: inc.ID, SubjectName: inc.SubjectName})
	}
	return out, nil
}
func (p fixturePages) GetAIOpsIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	if d := p.f.incidentDetail; d != nil && d.ID == id {
		return d, nil
	}
	for _, inc := range p.f.incidents {
		if inc.ID == id {
			return &aiops.IncidentDetail{Incident: *inc}, nil
		}
	}
	return nil, nil
}
func (p fixturePages) GetIncidentInvestigation(_ context.Context, id string, _ func(string) bool) (*model.IncidentInvestigation, error) {
	return p.f.investigations[id], nil
}
func (p fixturePages) GetIncidentConditionTarget(context.Context, *aiops.Incident) *model.ConditionTargetView {
	return p.f.conditionTarget
}

// fixtureErrors 错误页的入口：记下工具交来的「能不能看内容」
type fixtureErrors struct {
	f           *questionFixture
	listContent []bool
	detailQ     []errorgroups.DetailQuery
	detail      *model.ErrorGroupDetail
}

func (e *fixtureErrors) List(_ context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error) {
	e.listContent = append(e.listContent, q.CanReadContent)
	if q.Hidden.IsEmpty() {
		return e.f.errors, nil
	}
	// 像错误页的服务那样：名单命名空间里的错误不列、不算进汇总
	out := *e.f.errors
	out.Items = nil
	for _, it := range e.f.errors.Items {
		if q.Hidden.HasNamespace(it.Namespace) {
			out.Summary.Kinds--
			out.Summary.Occurrences -= it.Count
			continue
		}
		out.Items = append(out.Items, it)
	}
	return &out, nil
}
func (e *fixtureErrors) Detail(_ context.Context, q errorgroups.DetailQuery) (*model.ErrorGroupDetail, error) {
	e.detailQ = append(e.detailQ, q)
	if e.detail == nil {
		return nil, model.ErrErrorGroupNotFound
	}
	return e.detail, nil
}

// SLODomainDistribution 与查询层同一个函数
func (fixturePages) SLODomainDistribution(domain string, source, windowed, recent []slomodel.IngressSLO, mappings []*model.SLORouteMapping) model.LatencyDistributionResponse {
	return sloview.DomainDistribution(domain, source, windowed, recent, mappings)
}

func (p fixturePages) GetSLODomainLatency(context.Context, string, string, string) (*model.LatencyDistributionResponse, error) {
	return &model.LatencyDistributionResponse{StatusCodes: []model.StatusCodeBreakdown{}, Backends: []model.SLOBackendErrors{}}, nil
}
