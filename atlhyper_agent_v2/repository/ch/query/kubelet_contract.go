package query

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/common/metricnames"
)

// kubeletUsageRemedy 没采到时去看哪里
const kubeletUsageRemedy = "由每台节点上的 Agent 采，看它的采集器日志里 kubeletstats 与 prometheus/kubelet_volumes 的报错，和它的账号有没有 nodes/stats、nodes/metrics 的读权限"

// VerifyKubeletStatsCollected 核对容量查询与 Pod 曲线用到的 kubelet 用量采到了没有。
// 没采到时这里报警告：容量页的存储卷预测与「申请的和实际用的」会一直显示数据不够。
// 存储卷的只在集群里有 kubelet 该报的卷时才算没采到
func VerifyKubeletStatsCollected(ctx context.Context, client sdk.ClickHouseClient, objects ContractObjects) {
	if client == nil {
		return
	}
	seen, err := collectedKubeletUsage(ctx, client)
	if err != nil {
		logger.Warn("[契约自检] kubelet 用量采集核对查询失败", "err", err)
		return
	}
	missing := func(names []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return seen[name] })
	}

	if lost := missing(metricnames.KubeletStatsMetrics); len(lost) > 0 {
		logger.Warn("[契约自检] Pod 与容器的用量没有采到，容量页的实际用量与 Pod 曲线显示数据不够",
			"缺失", strings.Join(lost, ","), "处理", kubeletUsageRemedy)
	} else {
		logger.Info("[契约自检] 通过", "清单", "kubeletstats", "数量", len(metricnames.KubeletStatsMetrics))
	}

	lost := missing(volumeMetricNames())
	if len(lost) == 0 {
		logger.Info("[契约自检] 通过", "清单", "存储卷用量", "数量", len(metricnames.KubeletVolumeMetrics))
		return
	}
	claims, err := claimsWithUsage(ctx, objects)
	switch {
	case err != nil:
		logger.Warn("[契约自检] 存储卷用量没有采到，查不了集群里有没有该采的", "缺失", strings.Join(lost, ","), "err", err)
	case len(claims) == 0:
		logger.Info("[契约自检] 跳过：没有挂着的 PVC，或者都是本机目录类的卷（kubelet 不报它们的用量）", "清单", "存储卷用量")
	default:
		logger.Warn("[契约自检] 存储卷用量没有采到，容量页的存储卷显示数据不够",
			"缺失", strings.Join(lost, ","), "挂着的 PVC", len(claims), "处理", kubeletUsageRemedy)
	}
}

// kubeletStatsCollectedQuery 近 15 分钟采到了哪些 kubelet 用量
func kubeletStatsCollectedQuery() string {
	names := append(volumeMetricNames(), metricnames.KubeletStatsMetrics...)
	return "SELECT DISTINCT MetricName FROM otel_metrics_gauge WHERE MetricName IN ('" + strings.Join(names, "', '") +
		"') AND TimeUnix > now() - INTERVAL " + metricsCollectedWindow
}

// collectedKubeletUsage 近期采到了哪些 kubelet 用量
func collectedKubeletUsage(ctx context.Context, client sdk.ClickHouseClient) (map[string]bool, error) {
	rows, err := client.Query(ctx, kubeletStatsCollectedQuery())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		seen[name] = true
	}
	return seen, rows.Err()
}

// claimsWithUsage 运行中的 Pod 挂着的、kubelet 会报用量的 PVC（命名空间/名字）。
// 本机目录类的卷不算：它们没有自己的容量，kubelet 不报
func claimsWithUsage(ctx context.Context, objects ContractObjects) ([]string, error) {
	if objects.Pods == nil || objects.Volumes == nil {
		return nil, nil
	}
	pods, err := objects.Pods.List(ctx, "", model.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("读 Pod: %w", err)
	}
	volumes, err := objects.Volumes.List(ctx, model.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("读 PV: %w", err)
	}
	hostDirectory := map[string]bool{}
	for _, v := range volumes {
		if v.VolumeSourceType == "HostPath" {
			hostDirectory[v.ClaimRefNS+"/"+v.ClaimRefName] = true
		}
	}
	var claims []string
	for i := range pods {
		if !pods[i].IsRunning() {
			continue
		}
		for _, v := range pods[i].Volumes {
			claim := pods[i].GetNamespace() + "/" + v.Source
			if v.Type == "PVC" && !hostDirectory[claim] && !slices.Contains(claims, claim) {
				claims = append(claims, claim)
			}
		}
	}
	return claims, nil
}

// volumeMetricNames 存储卷指标在库里的名字
func volumeMetricNames() (names []string) {
	for _, metric := range metricnames.KubeletVolumeMetrics {
		names = append(names, metric.Name)
	}
	return names
}
