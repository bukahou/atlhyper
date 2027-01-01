package insight

import (
	"context"
	"errors"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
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
	Infra InfraSource
	// Platform 基础设施页结论里「集群底层」的来源；nil 时不说
	Platform  PlatformSource
	Resource  ResourceSource
	Services  ServicesSource
	Incidents IncidentsSource
	SLO       SLOSource
	Trace     TraceSource
	Capacity  CapacitySource
	Errors    ErrorsSource
}

// Service 按 scope 分派到对应的规则
type Service struct {
	rules map[string]rule
}

// NewInsightService 创建结论服务
func NewInsightService(src Sources) *Service {
	s := &Service{rules: map[string]rule{}}
	if src.Infra != nil {
		s.rules[phrases.ScopeInfra] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildInfra(ctx, src.Infra, src.Platform, req)
		}
		s.rules[phrases.ScopeNode] = func(ctx context.Context, req Request) (*model.Insight, error) { return buildNode(ctx, src.Infra, req) }
	}
	if src.SLO != nil {
		s.rules[phrases.ScopeSLO] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildSLO(ctx, src.SLO, req)
		}
	}
	if src.Capacity != nil {
		s.rules[phrases.ScopeCapacity] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildCapacity(ctx, src.Capacity, req)
		}
	}
	if src.Trace != nil {
		s.rules[phrases.ScopeTrace] = func(ctx context.Context, req Request) (*model.Insight, error) { return buildTrace(ctx, src.Trace, req) }
	}
	if src.Errors != nil {
		s.rules[phrases.ScopeErrors] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildErrors(ctx, src.Errors, req)
		}
	}
	if src.Incidents != nil {
		s.rules[phrases.ScopeIncidents] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildIncidents(ctx, src.Incidents, req)
		}
	}
	if src.Services != nil {
		s.rules[phrases.ScopeServices] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildServices(ctx, src.Services, req)
		}
		s.rules[phrases.ScopeService] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildService(ctx, src.Services, req)
		}
		s.rules[phrases.ScopeMap] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildMap(ctx, src.Services, req)
		}
	}
	if src.Resource != nil {
		s.rules[phrases.ScopeResource] = func(ctx context.Context, req Request) (*model.Insight, error) {
			return buildResource(ctx, src.Resource, req)
		}
	}
	return s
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
