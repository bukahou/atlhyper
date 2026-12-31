// command_options.go 可选的查询能力：装配时给了哪个，对应的指令才能执行。

package command

import (
	"context"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

// ConformanceRechecker 接入体检现查一个服务名（snapshot.ConformanceChecker 满足）
type ConformanceRechecker interface {
	RecheckService(ctx context.Context, service string) (*apm.ConformanceReport, error)
}

// WithConformanceRecheck 接入体检的现查（check_conformance）
func WithConformanceRecheck(c ConformanceRechecker) Option {
	return func(s *commandService) { s.conformance = c }
}

// Option 可选的一项：查询仓库（没接 ClickHouse 时都不给）、自己所在的命名空间
type Option func(*commandService)

// WithOwnNamespace Station 自己所在的命名空间（不在集群里跑时为空）
func WithOwnNamespace(namespace string) Option {
	return func(s *commandService) { s.ownNamespace = namespace }
}

// WithMiddlewareHistory 数据库、缓存的曲线查询（query_metrics 的 middleware_history 子动作）
func WithMiddlewareHistory(repo repository.MiddlewareHistoryRepository) Option {
	return func(s *commandService) { s.middlewareHistoryRepo = repo }
}

// WithPodSeriesQuery Pod 的资源曲线查询（query_metrics 的 get_pod_series / get_workload_series 子动作）
func WithPodSeriesQuery(repo repository.PodSeriesQueryRepository) Option {
	return func(s *commandService) { s.podSeriesQueryRepo = repo }
}

// WithIngressSeriesQuery 入口按格的请求数与错误率（query_metrics 的 ingress_series 子动作）
func WithIngressSeriesQuery(repo repository.IngressSeriesQueryRepository) Option {
	return func(s *commandService) { s.ingressSeriesQueryRepo = repo }
}

// WithRuntimeQuery 服务的运行时指标查询（query_metrics 的 get_runtime 子动作）
func WithRuntimeQuery(repo repository.RuntimeQueryRepository) Option {
	return func(s *commandService) { s.runtimeQueryRepo = repo }
}

// WithMachineLogsQuery 外面的机器的日志（query_machine_logs）
func WithMachineLogsQuery(repo repository.MachineLogRepository) Option {
	return func(s *commandService) { s.machineLogs = repo }
}

// WithGenAIQuery 调用大模型的链路查询（query_traces 的 genai_* 子动作）
func WithGenAIQuery(repo repository.GenAIQueryRepository) Option {
	return func(s *commandService) { s.genaiQueryRepo = repo }
}
