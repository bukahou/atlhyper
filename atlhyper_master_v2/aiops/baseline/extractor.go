// atlhyper_master_v2/aiops/baseline/extractor.go
// 从 ClusterSnapshot 和 OTelSnapshot 提取指标数据点
package baseline

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// ExtractMetrics 从快照和 OTelSnapshot 中提取所有实体指标
func ExtractMetrics(
	clusterID string,
	snap *cluster.ClusterSnapshot,
	otel *cluster.OTelSnapshot,
) []aiops.MetricDataPoint {
	var points []aiops.MetricDataPoint

	// 1. Node 指标（从 K8s Metrics Server: snap.Nodes[].Metrics）
	points = append(points, extractNodeMetrics(snap)...)

	// 2. Pod 指标（从 K8s 快照）
	points = append(points, extractPodMetrics(snap)...)

	// 3. OTel 信号（SLO + APM + Log + Enhanced Node）
	if otel != nil {
		points = append(points, extractIngressMetrics(otel)...)
		// Enhanced: APM / Log / 深度 Node（函数实现在 extractor_enhanced.go）
		points = append(points, extractAPMMetrics(otel)...)
		points = append(points, extractRuntimeMetrics(otel)...)
		points = append(points, extractLogMetrics(otel)...)
		points = append(points, extractEnhancedNodeMetrics(otel)...)
	}

	return points
}

func extractNodeMetrics(snap *cluster.ClusterSnapshot) []aiops.MetricDataPoint {
	var points []aiops.MetricDataPoint

	// 从 K8s Metrics Server 数据读取（snap.Nodes[].Metrics）
	// 不依赖 OTel/ClickHouse，Agent + Master 即可工作
	for i := range snap.Nodes {
		node := &snap.Nodes[i]
		if node.Metrics == nil {
			continue
		}
		key := aiops.EntityKey(aiops.ClusterScope, "node", node.GetName())

		// CPU/Memory 使用率（来自 K8s Metrics Server）
		if node.Metrics.CPU.UtilPct > 0 {
			points = append(points,
				aiops.MetricDataPoint{EntityKey: key, MetricName: "cpu_usage", Value: node.Metrics.CPU.UtilPct},
			)
		}
		if node.Metrics.Memory.UtilPct > 0 {
			points = append(points,
				aiops.MetricDataPoint{EntityKey: key, MetricName: "memory_usage", Value: node.Metrics.Memory.UtilPct},
			)
		}
	}
	return points
}

// extractPodMetrics 每个 Pod 的重启、是否在运行、没就绪的容器数。后两项不计：
//   - 滚动更新中被替换的 Pod（replacedPods）、副本够数时还在起的 Pod（startingPods）
//   - 正常跑完的 Pod（Succeeded）：容器已全部正常退出，不在运行、不就绪是终态而不是异常；
//     跑了很久的 Job Pod 一结束两项同时跳变，会被当成偏离。失败结束（Failed）的照计
func extractPodMetrics(snap *cluster.ClusterSnapshot) []aiops.MetricDataPoint {
	var points []aiops.MetricDataPoint
	excused := unreadyExcused(snap, time.Now())
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		key := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		restarts := float64(pod.Status.Restarts)
		isRunning := 0.0
		if pod.Status.Phase == "Running" {
			isRunning = 1.0
		}

		// 容器级指标
		var notReady float64
		var maxRestarts int32
		for j := range pod.Containers {
			c := &pod.Containers[j]
			if !c.Ready {
				notReady++
			}
			if c.RestartCount > maxRestarts {
				maxRestarts = c.RestartCount
			}
		}

		points = append(points,
			aiops.MetricDataPoint{EntityKey: key, MetricName: "restart_count", Value: restarts},
			aiops.MetricDataPoint{EntityKey: key, MetricName: "max_container_restarts", Value: float64(maxRestarts)},
		)
		if !excused[pod.Summary.Namespace+"/"+pod.Summary.Name] && !pod.IsSucceeded() {
			points = append(points,
				aiops.MetricDataPoint{EntityKey: key, MetricName: "is_running", Value: isRunning},
				aiops.MetricDataPoint{EntityKey: key, MetricName: "not_ready_containers", Value: notReady},
			)
		}
	}
	return points
}

// ExtractDeterministicAnomalies 从快照中提取确定性异常（绕过 EMA 冷启动），检测时刻取当前时刻
func ExtractDeterministicAnomalies(snap *cluster.ClusterSnapshot) []*aiops.AnomalyResult {
	return ExtractDeterministicAnomaliesAt(snap, time.Now(), nil)
}

// ExtractDeterministicAnomaliesAt 从快照中提取确定性异常，at 为这次检测的时刻；
// repeats 为上一次结束是近期第二次起的容器（CrashMemory.Observe 给，nil = 都按只结束过一次算）。
// 扫描容器状态和关联 Event，对 CrashLoopBackOff/OOMKilled 等确定性异常直接生成 AnomalyResult
func ExtractDeterministicAnomaliesAt(snap *cluster.ClusterSnapshot, at time.Time, repeats RepeatCrashes) []*aiops.AnomalyResult {
	now := at.Unix()
	var results []*aiops.AnomalyResult

	// 路径 B1: 容器状态异常
	results = append(results, extractContainerAnomalies(snap, now, repeats)...)

	// 路径 B2: Event 关联异常
	results = append(results, extractEventAnomalies(snap, now)...)

	// 路径 B3: Deployment 影响比例异常
	results = append(results, extractDeploymentImpact(snap, now)...)

	// 路径 B4: Node 压力确定性异常（来自 K8s Node Conditions，不依赖 OTel）
	results = append(results, extractNodePressure(snap, now)...)

	// 路径 B5: Job 判定失败（来自 Job 的状态条件）
	results = append(results, extractJobFailures(snap, now)...)

	return results
}

// extractNodePressure 从 Node Conditions 提取确定性压力异常
func extractNodePressure(snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	var results []*aiops.AnomalyResult
	for i := range snap.Nodes {
		node := &snap.Nodes[i]
		if node.Metrics == nil {
			continue
		}
		key := aiops.EntityKey(aiops.ClusterScope, "node", node.GetName())

		if node.Metrics.Pressure.MemoryPressure {
			results = append(results, &aiops.AnomalyResult{
				EntityKey: key, MetricName: "memory_pressure", Detail: "Node condition MemoryPressure=True",
				CurrentValue: 1, Baseline: 0, Deviation: 10,
				Score: 0.85, IsAnomaly: true, DetectedAt: now,
			})
		}
		if node.Metrics.Pressure.DiskPressure {
			results = append(results, &aiops.AnomalyResult{
				EntityKey: key, MetricName: "disk_pressure", Detail: "Node condition DiskPressure=True",
				CurrentValue: 1, Baseline: 0, Deviation: 10,
				Score: 0.80, IsAnomaly: true, DetectedAt: now,
			})
		}
		if node.Metrics.Pressure.PIDPressure {
			results = append(results, &aiops.AnomalyResult{
				EntityKey: key, MetricName: "pid_pressure", Detail: "Node condition PIDPressure=True",
				CurrentValue: 1, Baseline: 0, Deviation: 10,
				Score: 0.75, IsAnomaly: true, DetectedAt: now,
			})
		}
	}
	return results
}

// extractContainerAnomalies 从容器状态提取确定性异常
// 每个 Pod 只报告最严重的一个容器异常；滚动更新中被替换的、副本够数时还在起的 Pod 不报「没就绪」（其余原因照报）；
// 已经结束的 Pod（Succeeded / Failed）不报：容器都已结束，结束的原因会一直留在状态里，而 Pod 留在历史里多久就会被判多久
// （Job 的失败由 Job 失败那一条报）
func extractContainerAnomalies(snap *cluster.ClusterSnapshot, now int64, repeats RepeatCrashes) []*aiops.AnomalyResult {
	var results []*aiops.AnomalyResult
	excused := unreadyExcused(snap, time.Unix(now, 0))
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if pod.IsFinished() {
			continue
		}
		key := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		unreadyOK := excused[pod.Summary.Namespace+"/"+pod.Summary.Name]
		readySince, _ := pod.ReadySince()

		var worstReason, worstContainer string
		var worstScore float64
		for j := range pod.Containers {
			c := &pod.Containers[j]
			repeated := repeats.Has(pod.Summary.Namespace, pod.Summary.Name, c.Name)
			reason := classifyContainerAnomaly(c, readySince, time.Unix(now, 0), repeated)
			if reason == "" || (unreadyOK && reason == "NotReady") {
				continue
			}
			score := deterministicScore(reason)
			if score > worstScore {
				worstScore = score
				worstReason = reason
				worstContainer = pod.Containers[j].Name
			}
		}

		if worstReason != "" {
			results = append(results, &aiops.AnomalyResult{
				EntityKey:    key,
				MetricName:   "container_anomaly",
				CurrentValue: worstScore,
				Baseline:     0,
				Deviation:    worstScore * 10, // 高偏离度确保触发
				Score:        worstScore,
				IsAnomaly:    true,
				DetectedAt:   now,
				Detail:       containerReasonLine(worstContainer, worstReason, aiops.ReasonWords),
				ModelDetail:  containerReasonLine(worstContainer, worstReason, aiops.ReasonForModel),
				Reason:       worstReason,
			})
		}
	}
	return results
}

// reasonWording 原因码的一种写法：给人（aiops.ReasonWords）或给模型（aiops.ReasonForModel）；原文的模板只写一份，两种写法各套一次
type reasonWording func(signal, reason string) string

// containerReasonLine 「容器 <名>: <原因>」
func containerReasonLine(container, reason string, words reasonWording) string {
	return "容器 " + container + ": " + words(aiops.SignalContainerCrash, reason)
}

// classifyContainerAnomaly 判断容器异常原因（readySince 为 Pod 就绪条件变成 True 的时刻，没就绪或读不到为零值；now 为这次检测的时刻；
// repeated 为上一次结束是近期第二次起，见 RepeatCrashWindow）；返回空字符串表示无异常。
// 上一次结束的原因（lastState）会一直留在状态里直到下一次结束：只有结束时刻在 RecentCrashWindow 内才当作这次的原因，
// 已经结束的容器只看这一次结束的原因（state.terminated.reason）
func classifyContainerAnomaly(c *cluster.PodContainerDetail, readySince, now time.Time, repeated bool) string {
	// waiting 状态异常（最明确的信号）
	if c.State == "waiting" {
		switch c.StateReason {
		case "CrashLoopBackOff", "OOMKilled",
			"ImagePullBackOff", "ErrImagePull",
			"CreateContainerConfigError":
			return c.StateReason
		}
	}

	// 这一次因内存超限被结束（不是上一次：Pod 被删除时强制结束等，这一次的原因另有其事）
	if c.State == "terminated" && c.StateReason == "OOMKilled" {
		return "OOMKilled"
	}

	// running + 近期崩溃：容器刚重启回来，快照恰好抓到 running 瞬间；结束时刻不在 RecentCrashWindow 内的不算，
	// 结束之后已经稳定就绪的也不算（近期已经结束过的除外：反复崩溃的照旧挂满 RecentCrashWindow）
	if c.State == "running" && c.RestartCount > 0 && c.LastTerminationWithin(now.Add(-RecentCrashWindow), now.Add(clockSkew)) &&
		(repeated || !stablyReadyAfterCrash(c, readySince, now)) {
		if c.LastTerminationReason == "OOMKilled" {
			return "OOMKilled"
		}
		return "RecentCrash"
	}

	// 就绪探针失败：容器 running 但 Ready=false
	if c.State == "running" && !c.Ready {
		return "NotReady"
	}

	return ""
}

// RecentCrashWindow 运行中的容器上次终止在这段时间内，算「刚崩溃过」
const RecentCrashWindow = 10 * time.Minute

// RecentCrashStableReady 上次终止之后 Pod 重新就绪、并一直就绪了这么久，「刚崩溃过」提前结束（不等满 RecentCrashWindow）。
// 取状态机升级要保持的时长：从开事件到升级至少要 2 + 5 分钟，崩溃后两分钟内重新就绪的，信号在升级之前结束；
// 反复崩溃的每次重启后就绪不到这么久就又结束，信号与原来一样一直挂着
const RecentCrashStableReady = 5 * time.Minute

// stablyReadyAfterCrash 上一次终止之后 Pod 已重新就绪、并一直就绪满 RecentCrashStableReady（期间没有再终止）。
// 就绪之后又终止过的，上一次终止的时刻会晚于就绪时刻；就绪时刻早于上一次终止（没看到它掉过就绪）或读不到的不算
func stablyReadyAfterCrash(c *cluster.PodContainerDetail, readySince, now time.Time) bool {
	if !c.Ready || readySince.IsZero() {
		return false
	}
	at, ok := c.LastTerminatedAt()
	if !ok || readySince.Before(at) {
		return false
	}
	return now.Sub(readySince) >= RecentCrashStableReady
}

// clockSkew 结束时刻由 K8s 写、检测时刻由 Master 取，两边的钟差这么多以内照样算在这段时间里
const clockSkew = time.Minute

// ContainerAnomalyReasons 容器异常的全部原因代码（classifyContainerAnomaly 能返回的值；设置页「怎么判断」用）
var ContainerAnomalyReasons = []string{
	"CrashLoopBackOff", "OOMKilled", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "RecentCrash", "NotReady",
}

// deterministicScore 异常原因 → 固定分数
func deterministicScore(reason string) float64 {
	switch reason {
	case "OOMKilled":
		return 0.95
	case "CrashLoopBackOff":
		return 0.90
	case "CreateContainerConfigError":
		return 0.80
	case "RecentCrash":
		return 0.75
	case "ImagePullBackOff", "ErrImagePull":
		return 0.70
	case "NotReady":
		return 0.60
	default:
		return 0.50
	}
}

// extractEventAnomalies 从 K8s Event 提取关联异常信号
// 筛选 5 分钟内的 Critical Event，关联到已有 Pod 实体；说的那件事已经过去的不算（podEventOver）
func extractEventAnomalies(snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	cutoff := time.Unix(now, 0).Add(-5 * time.Minute)

	// 构建 Pod 存在性索引
	pods := make(map[string]*cluster.Pod, len(snap.Pods))
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		pods[aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)] = pod
	}

	// 每个 Pod 只报一次，证据取该 Pod 窗口内最近的一条
	latest := make(map[string]*cluster.Event)
	var order []string
	for i := range snap.Events {
		ev := &snap.Events[i]
		if !ev.IsCritical() || evidenceOnlyReasons[ev.Reason] {
			continue
		}
		if ev.InvolvedObject.Kind != "Pod" {
			continue
		}
		if ev.LastTimestamp.Before(cutoff) {
			continue
		}

		key := aiops.EntityKey(ev.InvolvedObject.Namespace, "pod", ev.InvolvedObject.Name)
		if pod := pods[key]; pod == nil || podEventOver(pod, ev.Reason) {
			continue
		}
		prev, seen := latest[key]
		if !seen {
			order = append(order, key)
		}
		if !seen || ev.LastTimestamp.After(prev.LastTimestamp) {
			latest[key] = ev
		}
	}

	results := make([]*aiops.AnomalyResult, 0, len(order))
	for _, key := range order {
		ev := latest[key]
		results = append(results, &aiops.AnomalyResult{
			EntityKey:    key,
			MetricName:   "critical_event",
			CurrentValue: 0.85,
			Baseline:     0,
			Deviation:    8.5,
			Score:        0.85,
			IsAnomaly:    true,
			DetectedAt:   now,
			Detail:       ev.Reason + ": " + truncateRunes(ev.Message, maxEventDetailRunes),
		})
	}

	return results
}

// evidenceOnlyReasons 只当证据、不单独打分的 critical 事件原因。
// Unhealthy = kubelet 每失败一次探针就发一条，此时 Pod 往往仍然 Ready（还没到 failureThreshold）。
// 真正的影响（摘流量 / 重启）由 classifyContainerAnomaly 从 Pod 实时状态判定（NotReady / RecentCrash）；
// 事件本身照常持久化，并进入 AI 分析上下文（enricher 直接读 cluster_events）。
var evidenceOnlyReasons = map[string]bool{
	"Unhealthy": true,
}

// maxEventDetailRunes event message 进入信号文本时的截断长度
const maxEventDetailRunes = 160

// truncateRunes 按字符截断（不切坏多字节字符）
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// deploymentInfo Deployment 不可用比例信息
type deploymentInfo struct {
	namespace        string
	name             string
	unavailableRatio float64
}

// extractDeploymentImpact Deployment 影响比例异常
// 当 Deployment 不可用比例 >= 50% 时，为该 Deployment 下的不健康 Pod 注入信号
func extractDeploymentImpact(snap *cluster.ClusterSnapshot, now int64) []*aiops.AnomalyResult {
	starting := startingPods(snap, time.Unix(now, 0))
	rsMap := buildRSToDeploymentMap(snap, starting)
	if len(rsMap) == 0 {
		return nil
	}

	var results []*aiops.AnomalyResult
	replaced := replacedPods(snap)
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		if pod.Summary.OwnerKind != "ReplicaSet" {
			continue
		}
		// 没就绪就是这里的「不健康」：滚动更新中被替换的、还在起的 Pod 不算
		if podKey := pod.Summary.Namespace + "/" + pod.Summary.Name; !isPodUnhealthy(pod) || replaced[podKey] || starting[podKey] {
			continue
		}

		lookupKey := pod.Summary.Namespace + "/" + pod.Summary.OwnerName
		info, ok := rsMap[lookupKey]
		if !ok {
			continue
		}

		score := deploymentImpactScore(info.unavailableRatio)
		if score == 0 {
			continue
		}

		key := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		results = append(results, &aiops.AnomalyResult{
			EntityKey:    key,
			MetricName:   "deployment_impact",
			CurrentValue: info.unavailableRatio,
			Baseline:     0,
			Deviation:    info.unavailableRatio * 10,
			Score:        score,
			IsAnomaly:    true,
			DetectedAt:   now,
			Detail:       fmt.Sprintf("Deployment %s/%s 不可用 %.0f%%", info.namespace, info.name, info.unavailableRatio*100),
		})
	}
	return results
}

// buildRSToDeploymentMap 构建 "namespace/rsName" -> deploymentInfo 映射
// 通过 snapshot.ReplicaSets 的 OwnerKind/OwnerName 反向关联 Deployment。还在起的 Pod（starting，startingPods 给出的）不算不可用
func buildRSToDeploymentMap(snap *cluster.ClusterSnapshot, starting map[string]bool) map[string]*deploymentInfo {
	startingIn := map[string]int32{} // 「命名空间/ReplicaSet」→ 几个
	for i := range snap.Pods {
		if p := &snap.Pods[i].Summary; starting[p.Namespace+"/"+p.Name] {
			startingIn[p.Namespace+"/"+p.OwnerName]++
		}
	}
	startingOf := map[string]int32{}
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.OwnerKind == "Deployment" {
			startingOf[rs.Namespace+"/"+rs.OwnerName] += startingIn[rs.Namespace+"/"+rs.Name]
		}
	}
	// Step 1: 索引 Deployment → deploymentInfo（按 namespace/name）
	depMap := make(map[string]*deploymentInfo, len(snap.Deployments))
	for i := range snap.Deployments {
		dep := &snap.Deployments[i]
		if dep.Summary.Replicas <= 0 {
			continue
		}
		depKey := dep.Summary.Namespace + "/" + dep.Summary.Name
		ratio := float64(max(dep.Summary.Replicas-dep.Summary.Ready-startingOf[depKey], 0)) / float64(dep.Summary.Replicas)
		depMap[depKey] = &deploymentInfo{
			namespace:        dep.Summary.Namespace,
			name:             dep.Summary.Name,
			unavailableRatio: ratio,
		}
	}

	// Step 2: 从 ReplicaSet 的 OwnerKind/OwnerName 反向关联 Deployment
	rsMap := make(map[string]*deploymentInfo)
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if rs.OwnerKind != "Deployment" {
			continue
		}
		parentKey := rs.Namespace + "/" + rs.OwnerName
		if info, ok := depMap[parentKey]; ok {
			rsKey := rs.Namespace + "/" + rs.Name
			rsMap[rsKey] = info
		}
	}
	return rsMap
}

// isPodUnhealthy 至少一个容器 Ready=false
func isPodUnhealthy(pod *cluster.Pod) bool {
	for j := range pod.Containers {
		if !pod.Containers[j].Ready {
			return true
		}
	}
	return false
}

// deploymentImpactScore 不可用比例 → 风险分数
// ratio >= 0.75 → 0.95, >= 0.50 → 0.80, < 0.50 → 0（不注入）
func deploymentImpactScore(ratio float64) float64 {
	switch {
	case ratio >= 0.75:
		return 0.95
	case ratio >= 0.50:
		return 0.80
	default:
		return 0
	}
}

// extractIngressMetrics 入口最近 5 分钟的错误率与平均耗时：失败不够 aiops.MinFailures 个的错误率只学不判；
// 平均耗时与服务的 P99 一样要请求够 aiops.MinServiceRequests 个才出。旧版 Agent 不带次数的（为 0）照旧都判
func extractIngressMetrics(otel *cluster.OTelSnapshot) []aiops.MetricDataPoint {
	var points []aiops.MetricDataPoint
	for _, ing := range otel.SLOIngress {
		key := aiops.IngressEntityKey(ing.ServiceKey)
		// 错误率已是 0-100 范围
		points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: "error_rate", Value: ing.ErrorRate, TooFew: ing.TotalRequests > 0 && ing.TotalErrors < aiops.MinFailures})
		if ing.TotalRequests == 0 || ing.TotalRequests >= aiops.MinServiceRequests {
			points = append(points, aiops.MetricDataPoint{EntityKey: key, MetricName: "avg_latency", Value: ing.AvgMs})
		}
	}
	return points
}
