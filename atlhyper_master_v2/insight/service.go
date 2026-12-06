package insight

import (
	"context"
	"errors"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// InfraSource 基础设施页的数据（service.Query 满足）
type InfraSource interface {
	GetInfraSummary(ctx context.Context, clusterID string) (*model.InfraSummary, error)
	ListNodeMetricsViews(ctx context.Context, clusterID string) ([]model.NodeMetricsView, error)
	GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error)
	GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error)
}

// Sources 各 scope 的数据来源；为 nil 的 scope 不登记
type Sources struct {
	Infra     InfraSource
	Resource  ResourceSource
	Services  ServicesSource
	Incidents IncidentsSource
	SLO       SLOSource
	// Probes SLO 页结论里证书那句的来源；nil 时不说证书
	Probes   ProbeListSource
	Trace    TraceSource
	Capacity CapacitySource
	Errors   ErrorsSource
	// IncidentSubjects 错误详情的结论写同时的事件的主体；nil 时只说「和一起事件同时」
	IncidentSubjects IncidentSubjectSource
}

// Service 按 scope 分派到对应的规则
type Service struct {
	rules map[string]rule
}

// NewInsightService 创建结论服务
func NewInsightService(src Sources) *Service {
	s := &Service{rules: map[string]rule{}}
	if src.Infra != nil {
		s.rules[ScopeInfra] = func(ctx context.Context, req Request) (*model.Insight, error) { return buildInfra(ctx, src.Infra, req) }
		s.rules[ScopeNode] = func(ctx context.Context, req Request) (*model.Insight, error) { return buildNode(ctx, src.Infra, req) }
	}
	if src.SLO != nil {
		s.rules[ScopeSLO] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildSLO(ctx, src.SLO, src.Probes, req)
		}
		s.rules[ScopeSLODomain] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildSLODomain(ctx, src.SLO, req)
		}
	}
	if src.Capacity != nil {
		s.rules[ScopeCapacity] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildCapacity(ctx, src.Capacity, req)
		}
	}
	if src.Trace != nil {
		s.rules[ScopeTrace] = func(ctx context.Context, req Request) (*model.Insight, error) { return buildTrace(ctx, src.Trace, req) }
	}
	if src.Errors != nil {
		s.rules[ScopeErrors] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildErrors(ctx, src.Errors, req)
		}
		s.rules[ScopeError] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildError(ctx, src.Errors, src.IncidentSubjects, req)
		}
	}
	if src.Incidents != nil {
		s.rules[ScopeIncidents] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildIncidents(ctx, src.Incidents, req)
		}
	}
	if src.Services != nil {
		s.rules[ScopeServices] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildServices(ctx, src.Services, req)
		}
		s.rules[ScopeService] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildService(ctx, src.Services, req)
		}
		s.rules[ScopeMap] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildMap(ctx, src.Services, req)
		}
	}
	if src.Resource != nil {
		s.rules[ScopeLogs] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildLogs(ctx, src.Resource, req)
		}
		s.rules[ScopeTraces] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildTraces(ctx, src.Resource, req)
		}
		s.rules[ScopeResource] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildResource(ctx, src.Resource, req)
		}
	}
	return s
}

// Scopes 已登记的 scope（网关按它登记路由）
func (s *Service) Scopes() []string {
	out := make([]string, 0, len(s.rules))
	for k := range s.rules {
		out = append(out, k)
	}
	return out
}

// Build 生成结论；数据还没就绪时返回 ErrNotReady
func (s *Service) Build(ctx context.Context, req Request) (*model.Insight, error) {
	r, ok := s.rules[req.Scope]
	if !ok {
		return nil, ErrUnknownScope
	}
	out, err := r(ctx, req)
	if errors.Is(err, model.ErrSnapshotNotReady) {
		return nil, ErrNotReady
	}
	if err != nil {
		return nil, err
	}
	out.Scope = req.Scope
	if out.Detail == nil {
		out.Detail = []model.Phrase{}
	}
	if out.Actions == nil {
		out.Actions = []model.InsightAction{}
	}
	return out, nil
}

var _ Builder = (*Service)(nil)
