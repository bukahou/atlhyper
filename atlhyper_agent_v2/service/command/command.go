// Package command 指令执行服务
//
// 本包实现 service.CommandService 接口，负责执行 Master 下发的指令。
//
// 支持的指令类型 (Action):
//   - scale: 扩缩容 Deployment
//   - restart: 重启 Deployment (滚动重启)
//   - update_image: 更新容器镜像
//   - delete: 删除资源 (Pod 或通用资源)
//   - get_logs: 获取 Pod 日志
//   - cordon: 封锁节点
//   - uncordon: 解封节点
//   - dynamic: 动态 API 调用 (AI 只读查询)
//
// 执行流程:
//  0. 核对指令所属的集群与本 Agent 一致，再核对目标是合法的资源名
//  1. 根据 Action 分发到对应的 handler
//  2. 解析 Params 中的参数
//  3. 调用 Repository 执行操作
//  4. 封装 Result 返回
package command

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/querytrack"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/service"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// commandService 指令执行服务实现
//
// 核心依赖:
//   - podRepo: Pod 查询 (日志获取)
//   - genericRepo: 所有写操作 + 动态查询
//   - traceQueryRepo: Trace 按需查询 (ClickHouse, 可选)
//   - logQueryRepo: Log 按需查询 (ClickHouse, 可选)
//   - metricsQueryRepo: Metrics 按需查询 (ClickHouse, 可选)
type commandService struct {
	clusterID   string // 本 Agent 所属的集群；只执行属于它的指令
	podRepo     repository.PodRepository
	genericRepo repository.GenericRepository

	// ClickHouse 查询仓库 (可选)
	traceQueryRepo   repository.TraceQueryRepository
	logQueryRepo     repository.LogQueryRepository
	metricsQueryRepo repository.MetricsQueryRepository

	// fetchProfile 抓剖析时取 Pod 剖析端口的内容；nil = 直连 HTTP（测试替换）
	fetchProfile profileFetcher
	// capacityQueryRepo 容量的两个子动作（query_metrics/capacity_*），与 metricsQueryRepo 同时有无
	capacityQueryRepo repository.CapacityQueryRepository
	probeQueryRepo    repository.ProbeQueryRepository
	genaiQueryRepo    repository.GenAIQueryRepository   // 调用大模型的链路（可选）
	runtimeQueryRepo  repository.RuntimeQueryRepository // 服务的运行时指标（可选）
	// podSeriesQueryRepo Pod 的资源曲线（可选）
	podSeriesQueryRepo repository.PodSeriesQueryRepository
	// ingressSeriesQueryRepo 入口按格的请求数与错误率（可选）
	ingressSeriesQueryRepo repository.IngressSeriesQueryRepository
	// conformance 接入体检的现查（可选，与 ClickHouse 同时有无）
	conformance ConformanceRechecker
}

// ConformanceRechecker 接入体检现查一个服务名（snapshot.ConformanceChecker 满足）
type ConformanceRechecker interface {
	RecheckService(ctx context.Context, service string) (*apm.ConformanceReport, error)
}

// WithConformanceRecheck 接入体检的现查（check_conformance）
func WithConformanceRecheck(c ConformanceRechecker) Option {
	return func(s *commandService) { s.conformance = c }
}

// Option 可选的查询仓库（没接 ClickHouse 时都不给）
type Option func(*commandService)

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

// WithGenAIQuery 调用大模型的链路查询（query_traces 的 genai_* 子动作）
func WithGenAIQuery(repo repository.GenAIQueryRepository) Option {
	return func(s *commandService) { s.genaiQueryRepo = repo }
}

// NewCommandService 创建指令服务
//
// clusterID 是本 Agent 所属的集群：指令带着它所属的集群，两者不一致的指令不执行。
func NewCommandService(
	clusterID string,
	podRepo repository.PodRepository,
	genericRepo repository.GenericRepository,
	traceQueryRepo repository.TraceQueryRepository,
	logQueryRepo repository.LogQueryRepository,
	metricsQueryRepo repository.MetricsQueryRepository,
	capacityQueryRepo repository.CapacityQueryRepository,
	probeQueryRepo repository.ProbeQueryRepository,
	opts ...Option,
) service.CommandService {
	s := &commandService{
		clusterID:         clusterID,
		podRepo:           podRepo,
		genericRepo:       genericRepo,
		traceQueryRepo:    traceQueryRepo,
		logQueryRepo:      logQueryRepo,
		metricsQueryRepo:  metricsQueryRepo,
		capacityQueryRepo: capacityQueryRepo,
		probeQueryRepo:    probeQueryRepo,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Execute 执行指令
//
// 根据 Command.Action 分发到对应的处理函数。
// 无论成功与否，都返回 Result，不返回 error。
//
// 返回值:
//   - Success=true: 执行成功，Data 包含返回数据 (如日志内容)
//   - Success=false: 执行失败，Error 包含错误信息
func (s *commandService) Execute(ctx context.Context, cmd *command.Command) *command.Result {
	start := time.Now()
	ctx, queries := querytrack.Start(ctx) // 有人在等结果：查询比定时刷新先拿到空位，并记下每条的用时

	result := &command.Result{
		CommandID:  cmd.ID,
		ExecutedAt: time.Now(),
	}

	var err error
	var data any
	// narrowed 来源 AI 的结果按名单去掉了什么（只计数，随结果交给 Master）
	var narrowed command.Narrowing

	// 指令带着它所属的集群：不是发给本集群的指令不执行，回报失败让 Master 知道它没有生效。
	// 没带集群的指令照常执行（早于本字段的 Master 不填它）
	if cmd.ClusterID != "" && cmd.ClusterID != s.clusterID {
		result.Success = false
		result.Error = fmt.Sprintf("指令属于集群 %q，本 Agent 属于集群 %q，集群不符，未执行", cmd.ClusterID, s.clusterID)
		result.Code = command.CodeRejected
		result.ExecTime = time.Since(start)
		return result
	}

	// 执行方自己守门：「来源 × 动作」不在允许名单里的不执行（不假设 Master 已经拦过）
	if err = command.CheckSource(cmd.Action, cmd.Source); err != nil {
		result.Success = false
		result.Error = fmt.Sprintf("%v，未执行", err)
		result.Code = command.CodeRejected
		result.ExecTime = time.Since(start)
		return result
	}

	// 来源 AI 不能访问系统命名空间（执行方自己核对，不假设 Master 已经拦过）
	if err = command.CheckAINamespace(cmd.Source, cmd.Namespace); err != nil {
		result.Success = false
		result.Error = fmt.Sprintf("%v，未执行", err)
		result.Code = command.CodeRejected
		result.ExecTime = time.Since(start)
		return result
	}

	// 写动作只对名单里的对象类型做（执行方自己核对，不假设 Master 已经拦过）
	if err = command.CheckTargetKind(cmd.Action, cmd.Kind); err != nil {
		result.Success = false
		result.Error = fmt.Sprintf("%v，未执行", err)
		result.Code = command.CodeRejected
		result.ExecTime = time.Since(start)
		return result
	}

	// 目标会成为 K8s API 请求的一部分：不是合法资源名的指令不执行
	if err = command.ValidateTarget(cmd.Namespace, cmd.Name); err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Code = command.CodeRejected
		result.ExecTime = time.Since(start)
		return result
	}

	// 写指令带着期望的对象而核对不了这种对象：不执行（能核对的由写的那一步核对，见 expect.go）
	if err = checkExpectKind(cmd); err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Code = command.CodeRejected
		result.ExecTime = time.Since(start)
		return result
	}

	switch cmd.Action {
	case command.ActionScale:
		err = s.handleScale(ctx, cmd)
	case command.ActionRestart:
		err = s.handleRestart(ctx, cmd)
	case command.ActionUpdateImage:
		err = s.handleUpdateImage(ctx, cmd)
	case command.ActionSetResources:
		err = s.handleSetResources(ctx, cmd)
	case command.ActionGetLogs:
		data, err = s.handleGetLogs(ctx, cmd)
	case command.ActionGetConfigMap:
		data, err = s.handleGetConfigMap(ctx, cmd)
	case command.ActionGetSecret:
		data, err = s.handleGetSecret(ctx, cmd)
	case command.ActionDynamic:
		data, narrowed, err = s.handleDynamic(ctx, cmd)
	case command.ActionDelete:
		err = s.handleDelete(ctx, cmd)
	case command.ActionCordon:
		err = s.handleCordon(ctx, cmd)
	case command.ActionUncordon:
		err = s.handleUncordon(ctx, cmd)
	case command.ActionQueryTraces:
		data, err = s.handleQueryTraces(ctx, cmd)
	case command.ActionQueryTraceDetail:
		data, err = s.handleQueryTraceDetail(ctx, cmd)
	case command.ActionQueryLogs:
		data, narrowed, err = s.handleQueryLogs(ctx, cmd)
	case command.ActionQueryMetrics:
		data, err = s.handleQueryMetrics(ctx, cmd)
	case command.ActionCaptureProfile:
		data, err = s.handleCaptureProfile(ctx, cmd)
	case command.ActionQueryProbes:
		data, err = s.handleQueryProbes(ctx, cmd)
	case command.ActionCheckConformance:
		data, err = s.handleCheckConformance(ctx, cmd)
	default:
		err = fmt.Errorf("unknown action: %s", cmd.Action)
	}

	result.ExecTime = time.Since(start)
	result.Timing = queries.Timing()

	if err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Code = resultCode(err)
	} else {
		result.Success = true
		if !narrowed.IsZero() {
			result.Narrowed = &narrowed
		}
		if data != nil {
			// 将返回数据转换为字符串
			switch v := data.(type) {
			case string:
				result.Output = v
			default:
				// 其他类型 JSON 序列化
				if b, e := json.Marshal(v); e == nil {
					result.Output = string(b)
				}
			}
		}
	}

	return result
}

// handleScale 处理扩缩容指令
func (s *commandService) handleScale(ctx context.Context, cmd *command.Command) error {
	var params command.ScaleParams
	if err := command.ParseParamsStrict(cmd.Params, &params); err != nil {
		return fmt.Errorf("invalid scale params: %w", err)
	}
	if err := params.Validate(); err != nil {
		return fmt.Errorf("invalid scale params: %w", err)
	}

	return s.genericRepo.ScaleWorkload(ctx, cmd.Kind, cmd.Namespace, cmd.Name, *params.Replicas, cmd.Guard())
}

// handleRestart 处理重启指令
func (s *commandService) handleRestart(ctx context.Context, cmd *command.Command) error {
	return s.genericRepo.RestartWorkload(ctx, cmd.Kind, cmd.Namespace, cmd.Name, cmd.Guard())
}

// handleUpdateImage 处理更新镜像指令
func (s *commandService) handleUpdateImage(ctx context.Context, cmd *command.Command) error {
	var params command.UpdateImageParams
	if err := command.ParseParamsStrict(cmd.Params, &params); err != nil {
		return fmt.Errorf("invalid update_image params: %w", err)
	}
	if err := params.Validate(); err != nil {
		return fmt.Errorf("invalid update_image params: %w", err)
	}

	return s.genericRepo.UpdateWorkloadImage(ctx, cmd.Kind, cmd.Namespace, cmd.Name, params.Container, params.Image, cmd.Guard())
}

// handleSetResources 改容器的 requests / limits（目前只支持 Deployment）
func (s *commandService) handleSetResources(ctx context.Context, cmd *command.Command) error {
	var params command.SetResourcesParams
	if err := command.ParseParamsStrict(cmd.Params, &params); err != nil {
		return fmt.Errorf("invalid set_resources params: %w", err)
	}
	if err := params.Validate(); err != nil {
		return fmt.Errorf("invalid set_resources params: %w", err)
	}
	return s.genericRepo.SetWorkloadResources(ctx, cmd.Kind, cmd.Namespace, cmd.Name, params.Container, params.Requests, params.Limits, cmd.Guard())
}

// handleCordon 处理封锁节点指令
func (s *commandService) handleCordon(ctx context.Context, cmd *command.Command) error {
	return s.genericRepo.CordonNode(ctx, cmd.Name, cmd.Guard())
}

// handleUncordon 处理解封节点指令
func (s *commandService) handleUncordon(ctx context.Context, cmd *command.Command) error {
	return s.genericRepo.UncordonNode(ctx, cmd.Name, cmd.Guard())
}

// handleGetLogs 处理获取日志指令
func (s *commandService) handleGetLogs(ctx context.Context, cmd *command.Command) (string, error) {
	var params command.GetLogsParams
	if cmd.Params != nil {
		if err := s.parseParams(cmd.Params, &params); err != nil {
			return "", fmt.Errorf("invalid log params: %w", err)
		}
	}

	// 强制 tailLines 范围（Master 已拒绝超出的请求；这里兜底，与 Master 的上限一致）
	const maxTailLines int64 = 1000
	if params.TailLines <= 0 {
		params.TailLines = 100
	}
	if params.TailLines > maxTailLines {
		params.TailLines = maxTailLines
	}

	// Container 为空时自动选择主容器（避免多容器 Pod 报错）
	if params.Container == "" {
		pod, err := s.podRepo.Get(ctx, cmd.Namespace, cmd.Name)
		if err == nil && len(pod.Containers) > 0 {
			for _, c := range pod.Containers {
				if !model_v3.IsSidecarContainer(c.Name) {
					params.Container = c.Name
					break
				}
			}
			if params.Container == "" {
				params.Container = pod.Containers[0].Name
			}
		}
	}

	return s.podRepo.GetLogs(ctx, cmd.Namespace, cmd.Name, model.LogOptions{
		Container:    params.Container,
		TailLines:    params.TailLines,
		SinceSeconds: params.SinceSeconds,
		Timestamps:   params.Timestamps,
		Previous:     params.Previous,
	})
}

// handleGetConfigMap 处理获取 ConfigMap 数据指令
func (s *commandService) handleGetConfigMap(ctx context.Context, cmd *command.Command) (map[string]string, error) {
	if cmd.Namespace == "" || cmd.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errInvalidParams)
	}
	return s.genericRepo.GetConfigMapData(ctx, cmd.Namespace, cmd.Name)
}

// handleGetSecret 处理获取 Secret 数据指令
func (s *commandService) handleGetSecret(ctx context.Context, cmd *command.Command) (map[string]string, error) {
	if cmd.Namespace == "" || cmd.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errInvalidParams)
	}
	return s.genericRepo.GetSecretData(ctx, cmd.Namespace, cmd.Name)
}

// handleDynamic 处理 AI 动态查询指令
//
// 将 AI 的高级语义 (command + kind) 翻译为 K8s API 路径，
// 通过 GenericRepository.Execute 执行只读 GET 请求。
//
// Params 格式:
//   - command: get / list / describe / get_events
//   - kind: Pod / Deployment / Node / ...
//   - label_selector: 标签过滤 (list 时使用)
//   - involved_kind: 事件关联资源类型 (get_events 时使用)
//   - involved_name: 事件关联资源名称 (get_events 时使用)
//
// 动态查询只有来源 AI 能发（command.CheckSource）：结果按 command 包的名单收窄（aiscope.go）——
// get / describe 的对象去掉 last-applied 注解与容器终止信息的文字；list / get_events 去掉系统命名空间（与指令带来的测试工具名单）的行；
// 指令带来的名单里有注解前缀时，各动作的结果都去掉命中的注解。
// 返回去掉了什么（只计数）
func (s *commandService) handleDynamic(ctx context.Context, cmd *command.Command) (string, command.Narrowing, error) {
	var narrowed command.Narrowing
	var params struct {
		Command       string `json:"command"`
		Kind          string `json:"kind"`
		LabelSelector string `json:"label_selector"`
		InvolvedKind  string `json:"involved_kind"`
		InvolvedName  string `json:"involved_name"`
		// Hidden Master 的测试工具名单（只在交给 Master 自己的 AI 时带）：list / get_events 的结果再去掉这些行，各动作的结果去掉命中的注解
		Hidden testtools.List `json:"hidden"`
	}
	if err := s.parseParams(cmd.Params, &params); err != nil {
		return "", narrowed, fmt.Errorf("%w: dynamic params: %v", errInvalidParams, err)
	}

	if params.Command == "" {
		return "", narrowed, fmt.Errorf("%w: command is required in params", errInvalidParams)
	}
	if params.Kind == "" && params.Command != "get_events" {
		return "", narrowed, fmt.Errorf("%w: kind is required in params", errInvalidParams)
	}

	// 构建 API 路径
	path, err := buildAPIPath(params.Command, params.Kind, cmd.Namespace, cmd.Name)
	if err != nil {
		return "", narrowed, fmt.Errorf("%w: build API path: %v", errInvalidParams, err)
	}

	// 构建查询参数
	query := map[string]string{}
	if params.LabelSelector != "" {
		query["labelSelector"] = params.LabelSelector
	}
	if params.Command == "get_events" {
		if fs := buildEventFieldSelector(params.InvolvedKind, params.InvolvedName); fs != "" {
			query["fieldSelector"] = fs
		}
	}

	// list 类请求强制限制返回数量
	if params.Command == "list" || params.Command == "get_events" {
		if _, hasLimit := query["limit"]; !hasLimit {
			query["limit"] = "200"
		}
	}

	// 执行查询
	resp, err := s.genericRepo.Execute(ctx, &model.DynamicRequest{
		Path:  path,
		Query: query,
	})
	if err != nil {
		return "", narrowed, fmt.Errorf("execute dynamic query: %w", err)
	}

	// HTTP 4xx/5xx 视为错误（按状态码归类：404 = 查不到对象）
	if resp.StatusCode >= 400 {
		return "", narrowed, &apiStatusError{status: resp.StatusCode, body: string(resp.Body)}
	}

	out := resp.Body
	switch params.Command {
	case "list", "get_events":
		// 不带命名空间时去掉系统命名空间的行（带了命名空间的，查询本身只在那个命名空间里）；
		// 带了测试工具名单时不论带不带命名空间都过一遍（事件按来源判，不看所在命名空间）
		if cmd.Namespace == "" || !params.Hidden.IsEmpty() {
			if out, narrowed.Rows, err = command.FilterAIItems(out, params.Hidden); err != nil {
				return "", command.Narrowing{}, fmt.Errorf("narrow dynamic list: %w", err)
			}
		}
	case "get", "describe":
		if out, narrowed.Fields, err = command.NarrowObjectForAI(out); err != nil {
			return "", command.Narrowing{}, fmt.Errorf("narrow dynamic object: %w", err)
		}
	}
	// 名单里的注解前缀：对象与列表里命中的注解去掉（排表格之前；名单没有注解前缀时原样）
	var annotations int
	if out, annotations, err = command.DropHiddenAnnotations(out, params.Hidden); err != nil {
		return "", command.Narrowing{}, fmt.Errorf("narrow dynamic annotations: %w", err)
	}
	narrowed.Fields += annotations

	// list 转为表格摘要（大幅压缩体积）
	if params.Command == "list" {
		return summarizeList(stripManagedFields(out)), narrowed, nil
	}
	// 其他情况: 保留完整 JSON（去 managedFields）
	return string(stripManagedFields(out)), narrowed, nil
}

// handleDelete 处理通用删除指令
func (s *commandService) handleDelete(ctx context.Context, cmd *command.Command) error {
	// 只实现了删 Pod（Master 下发前已校验，执行方按同一条规则再核对一次）
	if err := command.ValidateDeleteKind(cmd.Kind); err != nil {
		return err
	}
	var params struct {
		GracePeriodSeconds *int64 `json:"gracePeriodSeconds,omitempty"`
		Force              bool   `json:"force,omitempty"`
	}
	if cmd.Params != nil {
		if err := s.parseParams(cmd.Params, &params); err != nil {
			return fmt.Errorf("invalid delete params: %w", err)
		}
	}

	opts := model.DeleteOptions{
		GracePeriodSeconds: params.GracePeriodSeconds,
		Force:              params.Force,
	}

	return s.genericRepo.DeletePod(ctx, cmd.Namespace, cmd.Name, opts, cmd.Guard())
}

// parseParams 解析参数
func (s *commandService) parseParams(params any, target any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// =============================================================================
// Dynamic 查询辅助 (AI 专用)
// =============================================================================

// resourceInfo K8s 资源的 API 路径信息
type resourceInfo struct {
	APIPrefix    string // "/api/v1" 或 "/apis/apps/v1" 等
	Resource     string // 复数小写: "pods", "deployments"
	ClusterScope bool   // 是否集群级资源 (无需 namespace)
}

// kindToResource Kind → API 路径映射表。也是动态查询（只给 AI）能读的资源类型的允许名单：
// ⛔ 不含 Secret —— Secret 内容只走专用的 get_secret 指令（有自己的权限与审计）
var kindToResource = map[string]resourceInfo{
	// Core API (/api/v1)
	"Pod":                   {"/api/v1", "pods", false},
	"Node":                  {"/api/v1", "nodes", true},
	"Service":               {"/api/v1", "services", false},
	"ConfigMap":             {"/api/v1", "configmaps", false},
	"Event":                 {"/api/v1", "events", false},
	"Namespace":             {"/api/v1", "namespaces", true},
	"PersistentVolume":      {"/api/v1", "persistentvolumes", true},
	"PersistentVolumeClaim": {"/api/v1", "persistentvolumeclaims", false},
	"ServiceAccount":        {"/api/v1", "serviceaccounts", false},
	"ResourceQuota":         {"/api/v1", "resourcequotas", false},
	"LimitRange":            {"/api/v1", "limitranges", false},
	"Endpoints":             {"/api/v1", "endpoints", false},
	// Apps API (/apis/apps/v1)
	"Deployment":  {"/apis/apps/v1", "deployments", false},
	"StatefulSet": {"/apis/apps/v1", "statefulsets", false},
	"DaemonSet":   {"/apis/apps/v1", "daemonsets", false},
	"ReplicaSet":  {"/apis/apps/v1", "replicasets", false},
	// Batch API (/apis/batch/v1)
	"Job":     {"/apis/batch/v1", "jobs", false},
	"CronJob": {"/apis/batch/v1", "cronjobs", false},
	// Networking API (/apis/networking.k8s.io/v1)
	"Ingress":       {"/apis/networking.k8s.io/v1", "ingresses", false},
	"NetworkPolicy": {"/apis/networking.k8s.io/v1", "networkpolicies", false},
	// Autoscaling API (/apis/autoscaling/v2)
	"HorizontalPodAutoscaler": {"/apis/autoscaling/v2", "horizontalpodautoscalers", false},
	"HPA":                     {"/apis/autoscaling/v2", "horizontalpodautoscalers", false},
}

// buildAPIPath 根据 command/kind/namespace/name 构建 K8s API 路径
func buildAPIPath(command, kind, namespace, name string) (string, error) {
	if command == "get_events" {
		kind = "Event"
	}

	info, ok := kindToResource[kind]
	if !ok {
		return "", fmt.Errorf("unsupported kind: %s", kind)
	}

	switch command {
	case "list", "get_events":
		if info.ClusterScope || namespace == "" {
			return fmt.Sprintf("%s/%s", info.APIPrefix, info.Resource), nil
		}
		return fmt.Sprintf("%s/namespaces/%s/%s", info.APIPrefix, namespace, info.Resource), nil

	case "get", "describe":
		if name == "" {
			return "", fmt.Errorf("name is required for %s", command)
		}
		if info.ClusterScope {
			return fmt.Sprintf("%s/%s/%s", info.APIPrefix, info.Resource, name), nil
		}
		if namespace == "" {
			return "", fmt.Errorf("namespace is required for %s %s", command, kind)
		}
		return fmt.Sprintf("%s/namespaces/%s/%s/%s", info.APIPrefix, namespace, info.Resource, name), nil

	default:
		return "", fmt.Errorf("unsupported command: %s", command)
	}
}

// stripManagedFields 从 K8s API 响应中移除 managedFields
// managedFields 仅用于 Server-Side Apply 冲突检测，对 AI 分析无用但占 30-60% 体积
func stripManagedFields(data []byte) []byte {
	var obj map[string]interface{}
	if err := json.Unmarshal(data, &obj); err != nil {
		return data // 非 JSON 原样返回
	}
	removeManagedFields(obj)
	result, err := json.Marshal(obj)
	if err != nil {
		return data
	}
	return result
}

// removeManagedFields 递归移除 metadata.managedFields
func removeManagedFields(obj interface{}) {
	switch v := obj.(type) {
	case map[string]interface{}:
		if meta, ok := v["metadata"].(map[string]interface{}); ok {
			delete(meta, "managedFields")
		}
		// 递归处理 items（list 返回的数组）
		if items, ok := v["items"].([]interface{}); ok {
			for _, item := range items {
				removeManagedFields(item)
			}
		}
	}
}

// buildEventFieldSelector 构建 Event 查询的 fieldSelector
func buildEventFieldSelector(involvedKind, involvedName string) string {
	var selectors []string
	if involvedKind != "" {
		selectors = append(selectors, "involvedObject.kind="+involvedKind)
	}
	if involvedName != "" {
		selectors = append(selectors, "involvedObject.name="+involvedName)
	}
	return strings.Join(selectors, ",")
}
