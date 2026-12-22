// atlhyper_master_v2/service/query/overview.go
// 集群概览、Agent 状态、事件、单资源查询实现
package query

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// ==================== 集群查询 ====================

// ListClusters 列出所有集群
func (q *OverviewQuery) ListClusters(ctx context.Context) ([]agent.ClusterInfo, error) {
	agents, err := q.store.ListAgents()
	if err != nil {
		return nil, err
	}

	result := make([]agent.ClusterInfo, 0, len(agents))
	for _, a := range agents {
		info := agent.ClusterInfo{
			ClusterID: a.ClusterID,
			Status:    a.Status,
			LastSeen:  a.LastHeartbeat,
		}

		// 获取快照统计
		if snapshot, err := q.store.GetSnapshot(a.ClusterID); err == nil && snapshot != nil {
			info.NodeCount = len(snapshot.Nodes)
			info.PodCount = len(snapshot.Pods)
			info.OTelAvailable = snapshot.OTel != nil
		}

		result = append(result, info)
	}

	return result, nil
}

// ==================== Agent 状态查询 ====================

// GetAgentStatus 获取 Agent 状态
func (q *OverviewQuery) GetAgentStatus(ctx context.Context, clusterID string) (*agent.AgentStatus, error) {
	return q.store.GetAgentStatus(clusterID)
}

// ==================== 指令状态查询 ====================

// GetCommandStatus 获取指令状态：先看内存队列（进行中的以它为准）；已清出或主控重启过时查指令历史。
// 都没有返回 nil, nil。历史里的结果只留结论与失败类别（RedactStoredResult 去掉输出）。
func (q *OverviewQuery) GetCommandStatus(ctx context.Context, commandID string) (*command.Status, error) {
	status, err := q.bus.GetCommandStatus(commandID)
	if err != nil || status != nil || q.commandRepo == nil {
		return status, err
	}
	row, err := q.commandRepo.GetByCommandID(ctx, commandID)
	if err != nil || row == nil {
		return nil, err
	}
	return statusFromHistory(row), nil
}

func statusFromHistory(row *database.CommandHistory) *command.Status {
	status := &command.Status{
		CommandID:  row.CommandID,
		ClusterID:  row.ClusterID,
		Status:     row.Status,
		Issuer:     row.Issuer,
		CreatedAt:  row.CreatedAt,
		StartedAt:  row.StartedAt,
		FinishedAt: row.FinishedAt,
	}
	if stored := command.RedactStoredResult(row.Result); stored != "" {
		var result command.Result
		if json.Unmarshal([]byte(stored), &result) == nil {
			status.Result = &result
		}
	}
	return status
}

// ==================== Event 查询 ====================

// GetEvents 获取实时 Events：按条件过滤后最新的在前，再分页；total 是分页前符合条件的条数
func (q *OverviewQuery) GetEvents(ctx context.Context, clusterID string, opts model.EventQueryOpts) ([]cluster.Event, int, error) {
	events, err := q.store.GetEvents(clusterID)
	if err != nil {
		return nil, 0, err
	}

	result := make([]cluster.Event, 0, len(events))
	for _, e := range events {
		// 过滤
		if opts.Type != "" && e.Type != opts.Type {
			continue
		}
		if opts.Reason != "" && e.Reason != opts.Reason {
			continue
		}
		if !opts.Since.IsZero() && e.LastTimestamp.Before(opts.Since) {
			continue
		}
		result = append(result, e)
	}

	sort.SliceStable(result, func(i, j int) bool { return result[i].LastTimestamp.After(result[j].LastTimestamp) })
	total := len(result)

	// 分页
	if opts.Offset > 0 && opts.Offset < len(result) {
		result = result[opts.Offset:]
	}
	if opts.Limit > 0 && opts.Limit < len(result) {
		result = result[:opts.Limit]
	}

	return result, total, nil
}

// GetEventsByResource 按资源查询 Events。kind 不分大小写：旧界面传 K8s 的写法（Deployment），新界面传小写（deployment）
func (q *OverviewQuery) GetEventsByResource(ctx context.Context, clusterID, kind, namespace, name string) ([]cluster.Event, error) {
	events, err := q.store.GetEvents(clusterID)
	if err != nil {
		return nil, err
	}

	result := make([]cluster.Event, 0)
	for _, e := range events {
		if strings.EqualFold(e.InvolvedObject.Kind, kind) && e.InvolvedObject.Namespace == namespace && e.InvolvedObject.Name == name {
			result = append(result, e)
		}
	}

	return result, nil
}

// ==================== 概览查询 ====================

// GetOverview 获取集群概览
func (q *OverviewQuery) GetOverview(ctx context.Context, clusterID string) (*cluster.ClusterOverview, error) {
	// 获取快照
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, nil
	}

	// 使用快照的 Summary
	summary := snapshot.Summary

	// 计算百分比
	nodeReadyPct := 0.0
	if summary.TotalNodes > 0 {
		nodeReadyPct = float64(summary.ReadyNodes) / float64(summary.TotalNodes) * 100
	}

	podReadyPct := 0.0
	if summary.TotalPods > 0 {
		podReadyPct = float64(summary.RunningPods) / float64(summary.TotalPods) * 100
	}

	// 构建健康状态
	healthStatus := cluster.CalculateHealthStatus(nodeReadyPct, podReadyPct)
	healthReason := cluster.CalculateHealthReason(nodeReadyPct, podReadyPct)

	// 计算集群 CPU/Memory 使用率
	var totalCPUAllocatable, totalCPUUsage int64
	var totalMemAllocatable, totalMemUsage int64
	nodeUsages := make([]cluster.NodeUsage, 0, len(snapshot.Nodes))
	var peakCPU, peakMem float64
	var peakCPUNode, peakMemNode string

	for _, node := range snapshot.Nodes {
		// 用量或可分配量认不出的，这个节点的那一项不计入合计
		var cpuRaw, memRaw string
		if node.Metrics != nil {
			cpuRaw, memRaw = node.Metrics.CPU.Usage, node.Metrics.Memory.Usage
		}
		cpuUsage, cpuAllocatable := usageOfAllocatable(cpuRaw, node.Allocatable.CPU, model_v3.ParseCPU)
		memUsage, memAllocatable := usageOfAllocatable(memRaw, node.Allocatable.Memory, model_v3.ParseMemory)

		totalCPUAllocatable += cpuAllocatable
		totalCPUUsage += cpuUsage
		totalMemAllocatable += memAllocatable
		totalMemUsage += memUsage

		// 计算单节点使用率
		nodeCPUPct := 0.0
		nodeMemPct := 0.0
		if cpuAllocatable > 0 {
			nodeCPUPct = float64(cpuUsage) / float64(cpuAllocatable) * 100
		}
		if memAllocatable > 0 {
			nodeMemPct = float64(memUsage) / float64(memAllocatable) * 100
		}

		// 只添加有 metrics 数据的节点
		if cpuUsage > 0 || memUsage > 0 {
			nodeUsages = append(nodeUsages, cluster.NodeUsage{
				Node:     node.GetName(),
				CPUUsage: nodeCPUPct,
				MemUsage: nodeMemPct,
			})

			// 记录峰值
			if nodeCPUPct > peakCPU {
				peakCPU = nodeCPUPct
				peakCPUNode = node.GetName()
			}
			if nodeMemPct > peakMem {
				peakMem = nodeMemPct
				peakMemNode = node.GetName()
			}
		}
	}

	// 计算集群总使用率
	clusterCPUPct := 0.0
	clusterMemPct := 0.0
	if totalCPUAllocatable > 0 {
		clusterCPUPct = float64(totalCPUUsage) / float64(totalCPUAllocatable) * 100
	}
	if totalMemAllocatable > 0 {
		clusterMemPct = float64(totalMemUsage) / float64(totalMemAllocatable) * 100
	}

	hasMetrics := len(nodeUsages) > 0

	// ==================== 告警数据（全部从数据库获取）====================
	recentAlerts := make([]cluster.RecentAlert, 0)
	alertTotal := 0

	// 1. 告警趋势（完整的 24 小时时间线，按资源类型统计）
	// 时间范围：从当前小时向前推 23 小时，共 24 个点。
	// 按 UTC 小时分桶：库里按 UTC 存、SQLite 的 strftime 也按 UTC 出 key，与进程所在时区无关
	now := time.Now().UTC()
	currentHour := now.Truncate(time.Hour)

	// 初始化 24 个时间点，每个时间点的 Kinds 为空 map
	alertTrend := make([]cluster.AlertTrendPoint, 24)
	hourToIndex := make(map[string]int)
	for i := 0; i < 24; i++ {
		t := currentHour.Add(time.Duration(i-23) * time.Hour)
		alertTrend[i] = cluster.AlertTrendPoint{
			At:    t,
			Kinds: make(map[string]int),
		}
		hourToIndex[t.Format("2006-01-02T15")] = i
	}

	if q.eventRepo != nil {
		// 从数据库获取按小时和资源类型统计的数据
		hourlyKindStats, err := q.eventRepo.CountByHourAndKind(ctx, clusterID, 24)
		if err != nil {
			return nil, fmt.Errorf("读取告警趋势: %w", err)
		}
		for _, h := range hourlyKindStats {
			if idx, ok := hourToIndex[h.Hour]; ok {
				alertTrend[idx].Kinds[h.Kind] = h.Count
				alertTotal += h.Count
			}
		}

		// 2. 最近告警（最近 10 条 Warning 事件）
		since24h := now.Add(-24 * time.Hour)
		dbEvents, err := q.eventRepo.ListByCluster(ctx, clusterID, database.EventQueryOpts{
			Since: since24h,
			Limit: 10,
		})
		if err != nil {
			return nil, fmt.Errorf("读取最近告警: %w", err)
		}
		for _, e := range dbEvents {
			recentAlerts = append(recentAlerts, cluster.RecentAlert{
				Timestamp: e.LastTimestamp.UTC().Format(time.RFC3339),
				Severity:  "warning", // 数据库只存 Warning
				Kind:      e.InvolvedKind,
				Namespace: e.InvolvedNamespace,
				Name:      e.InvolvedName,
				Message:   e.Message,
				Reason:    e.Reason,
			})
		}
	}

	// ==================== 计算工作负载统计 ====================

	// Deployments 统计
	deploymentTotal := len(snapshot.Deployments)
	deploymentReady := 0
	for _, d := range snapshot.Deployments {
		if d.IsHealthy() {
			deploymentReady++
		}
	}

	// StatefulSets 统计
	statefulSetTotal := len(snapshot.StatefulSets)
	statefulSetReady := 0
	for _, s := range snapshot.StatefulSets {
		if s.IsHealthy() {
			statefulSetReady++
		}
	}

	// DaemonSets 统计
	daemonSetTotal := len(snapshot.DaemonSets)
	daemonSetReady := 0
	for _, d := range snapshot.DaemonSets {
		if d.IsHealthy() {
			daemonSetReady++
		}
	}

	// Jobs 统计
	jobTotal := len(snapshot.Jobs)
	jobRunning := 0
	jobSucceeded := 0
	jobFailed := 0
	for _, j := range snapshot.Jobs {
		if j.Active > 0 {
			jobRunning++
		}
		if j.Complete && j.Succeeded > 0 {
			jobSucceeded++
		}
		if j.IsFailed() {
			jobFailed++
		}
	}

	// Pod 状态分布
	podTotal := len(snapshot.Pods)
	podRunning := 0
	podPending := 0
	podFailed := 0
	podSucceeded := 0
	podUnknown := 0
	for _, p := range snapshot.Pods {
		switch p.Status.Phase {
		case "Running":
			podRunning++
		case "Pending":
			podPending++
		case "Failed":
			podFailed++
		case "Succeeded":
			podSucceeded++
		default:
			podUnknown++
		}
	}

	// 计算百分比
	runningPct := 0.0
	pendingPct := 0.0
	failedPct := 0.0
	succeededPct := 0.0
	if podTotal > 0 {
		runningPct = float64(podRunning) / float64(podTotal) * 100
		pendingPct = float64(podPending) / float64(podTotal) * 100
		failedPct = float64(podFailed) / float64(podTotal) * 100
		succeededPct = float64(podSucceeded) / float64(podTotal) * 100
	}

	// 构建响应
	overview := &cluster.ClusterOverview{
		ClusterID: clusterID,
		Cards: cluster.OverviewCards{
			ClusterHealth: cluster.ClusterHealth{
				Status:           healthStatus,
				Reason:           healthReason,
				NodeReadyPercent: nodeReadyPct,
				PodReadyPercent:  podReadyPct,
				NodeReadyStatus:  cluster.NodeReadyStatus(nodeReadyPct),
				PodReadyStatus:   cluster.PodReadyStatus(podReadyPct),
			},
			NodeReady: cluster.ResourceReady{
				Total:   summary.TotalNodes,
				Ready:   summary.ReadyNodes,
				Percent: nodeReadyPct,
			},
			CPUUsage:  cluster.ResourcePercent{Percent: clusterCPUPct},
			MemUsage:  cluster.ResourcePercent{Percent: clusterMemPct},
			Events24h: alertTotal,
		},
		Workloads: cluster.OverviewWorkloads{
			Summary: cluster.WorkloadSummary{
				Deployments:  cluster.WorkloadStatus{Total: deploymentTotal, Ready: deploymentReady},
				DaemonSets:   cluster.WorkloadStatus{Total: daemonSetTotal, Ready: daemonSetReady},
				StatefulSets: cluster.WorkloadStatus{Total: statefulSetTotal, Ready: statefulSetReady},
				Jobs:         cluster.JobStatus{Total: jobTotal, Running: jobRunning, Succeeded: jobSucceeded, Failed: jobFailed},
			},
			PodStatus: cluster.PodStatusDistribution{
				Total:            podTotal,
				Running:          podRunning,
				Pending:          podPending,
				Failed:           podFailed,
				Succeeded:        podSucceeded,
				Unknown:          podUnknown,
				RunningPercent:   runningPct,
				PendingPercent:   pendingPct,
				FailedPercent:    failedPct,
				SucceededPercent: succeededPct,
			},
			PeakStats: &cluster.PeakStats{
				PeakCPU:     peakCPU,
				PeakCPUNode: peakCPUNode,
				PeakMem:     peakMem,
				PeakMemNode: peakMemNode,
				HasData:     hasMetrics,
			},
		},
		Alerts: cluster.OverviewAlerts{
			Trend: alertTrend,
			Totals: cluster.AlertTotals{
				Critical: 0,          // 不再区分严重程度
				Warning:  alertTotal, // 全部告警数
				Info:     0,
			},
			Recent: recentAlerts,
		},
		Nodes: cluster.OverviewNodes{
			Usage: nodeUsages,
		},
	}

	return overview, nil
}

// usageOfAllocatable 一项资源的用量与可分配量；有一个认不出时两个都是 0（只少算其中一个会把使用率算歪）
func usageOfAllocatable(usage, allocatable string, parse func(string) (int64, bool)) (used, total int64) {
	used, okUsed := parse(usage)
	total, okTotal := parse(allocatable)
	if !okUsed || !okTotal {
		return 0, 0
	}
	return used, total
}
