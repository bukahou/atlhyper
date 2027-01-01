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
	"time"

	"AtlHyper/atlhyper_station/querytrack"
	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/service"
	"AtlHyper/model/command"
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
	// ownNamespace Station 自己所在的命名空间（WithOwnNamespace）：判断哪些 Secret 是 AtlHyper 自己的
	ownNamespace string

	// ClickHouse 查询仓库 (可选)
	traceQueryRepo   repository.TraceQueryRepository
	logQueryRepo     repository.LogQueryRepository
	metricsQueryRepo repository.MetricsQueryRepository

	// fetchProfile 抓剖析时取 Pod 剖析端口的内容；nil = 直连 HTTP（测试替换）
	fetchProfile profileFetcher
	// capacityQueryRepo 容量的两个子动作（query_metrics/capacity_*），与 metricsQueryRepo 同时有无
	capacityQueryRepo     repository.CapacityQueryRepository
	probeQueryRepo        repository.ProbeQueryRepository
	genaiQueryRepo        repository.GenAIQueryRepository        // 调用大模型的链路（可选）
	middlewareHistoryRepo repository.MiddlewareHistoryRepository // 数据库、缓存的曲线（可选）
	runtimeQueryRepo      repository.RuntimeQueryRepository      // 服务的运行时指标（可选）
	// hourStatsRepo 链路与日志按整点小时的统计（可选）
	hourStatsRepo repository.HourStatsRepository
	// history 机器与网址按整点小时的统计（可选）
	history *historyHours
	// podSeriesQueryRepo Pod 的资源曲线（可选）
	podSeriesQueryRepo repository.PodSeriesQueryRepository
	// ingressSeriesQueryRepo 入口按格的请求数与错误率（可选）
	ingressSeriesQueryRepo repository.IngressSeriesQueryRepository
	machineLogs            repository.MachineLogRepository // 外面的机器的日志（可选）
	// conformance 接入体检的现查（可选，与 ClickHouse 同时有无）
	conformance ConformanceRechecker
}

// Deps 指令服务要的。没有接 ClickHouse 时后面五样为 nil，对应的指令回「查不了」
type Deps struct {
	ClusterID string // 本站点所属的集群：指令带着它所属的集群，两者不一致的不执行
	Pods      repository.PodRepository
	Generic   repository.GenericRepository
	Traces    repository.TraceQueryRepository
	Logs      repository.LogQueryRepository
	Metrics   repository.MetricsQueryRepository
	Capacity  repository.CapacityQueryRepository
	Probes    repository.ProbeQueryRepository
}

// NewCommandService 创建指令服务
func NewCommandService(deps Deps, opts ...Option) service.CommandService {
	s := &commandService{
		clusterID:         deps.ClusterID,
		podRepo:           deps.Pods,
		genericRepo:       deps.Generic,
		traceQueryRepo:    deps.Traces,
		logQueryRepo:      deps.Logs,
		metricsQueryRepo:  deps.Metrics,
		capacityQueryRepo: deps.Capacity,
		probeQueryRepo:    deps.Probes,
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
		result.Error = fmt.Sprintf("指令属于集群 %q，本 Station 属于集群 %q，集群不符，未执行", cmd.ClusterID, s.clusterID)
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

	// AtlHyper 自己的工作负载不换镜像、不改副本数（执行方自己核对，不假设 Master 已经拦过）
	if err = s.refuseOwnWorkload(ctx, cmd); err != nil {
		result.Success = false
		result.Error = err.Error()
		result.Code = resultCode(err)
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
	case command.ActionQueryMachineLogs:
		data, err = s.handleQueryMachineLogs(ctx, cmd)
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

// parseParams 解析参数
func (s *commandService) parseParams(params any, target any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}
