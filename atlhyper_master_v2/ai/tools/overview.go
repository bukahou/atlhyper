package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// ErrNoClusterData 这个集群还没有上报过数据（或已离线、快照过期）
var ErrNoClusterData = errors.New("该集群还没有数据")

// ErrNotWired 工具要读的那一页的数据源没有接上（装配缺了一项）
var ErrNotWired = errors.New("数据源没有接上")

func errNotWired(what string) error { return fmt.Errorf("%w：%s", ErrNotWired, what) }

type listClustersParams struct{}

type clusterOverviewParams struct{}

// overviewTools 集群列表与概览：不深入任何资源，只回答「有哪些集群、整体怎么样」
func overviewTools(d Deps) []*toolkit.Tool {
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[listClustersParams]{
			Name:        "list_clusters",
			Description: "列出正在上报的集群：集群 ID、在线状态、最近上报时间、节点与 Pod 数量。不知道有哪些集群、或要确认某个集群是否在线时先用它。",
			Permission:  toolkit.PermClusterRead,
			Sensitivity: toolkit.S0Shape,
			NoCluster:   true,
			Handler: func(ctx context.Context, _ string, _ listClustersParams) (string, error) {
				clusters, err := d.Clusters.ListClusters(ctx)
				if err != nil {
					return "", fmt.Errorf("列出集群失败: %w", err)
				}
				if clusters == nil {
					clusters = []agent.ClusterInfo{}
				}
				return marshal(map[string]any{"clusters": clusters, "total": len(clusters)})
			},
		}),
		toolkit.MustDefine(toolkit.Spec[clusterOverviewParams]{
			Name: "get_cluster_overview",
			Description: "集群概览：健康状态与原因、节点与 Pod 的就绪情况、各类工作负载数量、最近的告警。" +
				"想知道「集群现在整体怎么样」时先用它。" + collectionNote,
			Mentions: []toolkit.Mention{
				{Tools: []string{"get_cluster_risk"}, Text: "要找出最可疑的实体用 %s。"},
				{Tools: []string{"query_nodes"}, Text: "节点的 CPU、内存、磁盘、温度用 %s（与基础设施页同一份）。"},
			},
			Permission:  toolkit.PermClusterRead,
			Sensitivity: toolkit.S0Shape,
			Handler: func(ctx context.Context, clusterID string, _ clusterOverviewParams) (string, error) {
				overview, err := d.Overview.GetOverview(ctx, clusterID)
				if err != nil {
					return "", fmt.Errorf("读取集群概览失败: %w", err)
				}
				if overview == nil {
					return "", fmt.Errorf("%w：%s", ErrNoClusterData, clusterID)
				}
				out := overviewForModel(overview)
				if d.Snapshots != nil {
					snap, err := d.Snapshots.GetSnapshot(clusterID)
					if err != nil {
						return "", fmt.Errorf("读集群快照失败: %w", err)
					}
					if snap != nil {
						out["collection"] = overviewCollection(snap, time.Now())
					}
				}
				return marshal(out)
			},
		}),
	}
}

// collectionNote 交给模型的数量 / 清单里 collection 的读法（各工具同一句）
const collectionNote = "collection 是各类这一轮采没采到（state：collected 这一轮采到 / reused 这一轮没采到、是 lastSuccessAt 那次采到的 / " +
	"not_collected 没采到、也没有可沿用的）：没采到的那类数量是 0 不代表集群里没有，⛔ 不要说成「没有」；reason 是知道时的原因。"

// overviewCollection 概览里各个数量所依据的那几类这一轮采没采到（与资源列表同一个函数）；键与 workloads.summary 的写法一致
func overviewCollection(snap *cluster.ClusterSnapshot, now time.Time) map[string]model.ListCollection {
	kinds := map[string]string{
		"nodes": cluster.StaleKindNodes, "pods": cluster.StaleKindPods, "deployments": cluster.StaleKindDeployments,
		"daemonSets": cluster.StaleKindDaemonSets, "statefulSets": cluster.StaleKindStatefulSets, "jobs": cluster.StaleKindJobs,
	}
	out := make(map[string]model.ListCollection, len(kinds))
	for key, staleKind := range kinds {
		out[key] = convert.ListCollectionOf(snap, staleKind, now)
	}
	return out
}

// overviewForModel 概览去掉节点用量（概览里的是 K8s 的资源用量，与基础设施页、总览的节点读数不是一个出处；节点读数只由 query_nodes 给）。
// 去掉的项不留零值（零值会被当成「用量 0%」）
func overviewForModel(o *cluster.ClusterOverview) map[string]any {
	return map[string]any{
		"clusterId": o.ClusterID,
		"cards":     map[string]any{"clusterHealth": o.Cards.ClusterHealth, "nodeReady": o.Cards.NodeReady, "events24h": o.Cards.Events24h},
		"workloads": map[string]any{"summary": o.Workloads.Summary, "podStatus": o.Workloads.PodStatus},
		"alerts":    o.Alerts,
	}
}
