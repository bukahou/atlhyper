// snapshot_kinds.go 快照采哪些资源、各写进快照的哪个字段；并发与记账在 kind_collector.go。

package snapshot

import (
	"context"

	"AtlHyper/atlhyper_station/model"
	"AtlHyper/model/cluster"
)

// kindCollectors 20 类 K8s 资源的采集器，结果写入 snapshot
func (s *snapshotService) kindCollectors(ctx context.Context, snapshot *cluster.ClusterSnapshot) []kindCollector {
	opts := model.ListOptions{}
	type snap = cluster.ClusterSnapshot
	collectors := []kindCollector{
		collectorFor(cluster.StaleKindPods, true, snapshot,
			func(c *snap) *[]cluster.Pod { return &c.Pods },
			func() ([]cluster.Pod, error) { return s.kinds.Pods.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindNodes, true, snapshot,
			func(c *snap) *[]cluster.Node { return &c.Nodes },
			func() ([]cluster.Node, error) { return s.kinds.Nodes.List(ctx, opts) }),
		collectorFor(cluster.StaleKindDeployments, false, snapshot,
			func(c *snap) *[]cluster.Deployment { return &c.Deployments },
			func() ([]cluster.Deployment, error) { return s.kinds.Deployments.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindStatefulSets, false, snapshot,
			func(c *snap) *[]cluster.StatefulSet { return &c.StatefulSets },
			func() ([]cluster.StatefulSet, error) { return s.kinds.StatefulSets.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindDaemonSets, false, snapshot,
			func(c *snap) *[]cluster.DaemonSet { return &c.DaemonSets },
			func() ([]cluster.DaemonSet, error) { return s.kinds.DaemonSets.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindReplicaSets, false, snapshot,
			func(c *snap) *[]cluster.ReplicaSet { return &c.ReplicaSets },
			func() ([]cluster.ReplicaSet, error) { return s.kinds.ReplicaSets.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindServices, false, snapshot,
			func(c *snap) *[]cluster.Service { return &c.Services },
			func() ([]cluster.Service, error) { return s.kinds.Services.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindIngresses, false, snapshot,
			func(c *snap) *[]cluster.Ingress { return &c.Ingresses },
			func() ([]cluster.Ingress, error) { return s.kinds.Ingresses.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindConfigMaps, false, snapshot,
			func(c *snap) *[]cluster.ConfigMap { return &c.ConfigMaps },
			func() ([]cluster.ConfigMap, error) { return s.kinds.ConfigMaps.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindSecrets, false, snapshot,
			func(c *snap) *[]cluster.Secret { return &c.Secrets },
			func() ([]cluster.Secret, error) { return s.kinds.Secrets.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindNamespaces, false, snapshot,
			func(c *snap) *[]cluster.Namespace { return &c.Namespaces },
			func() ([]cluster.Namespace, error) { return s.kinds.Namespaces.List(ctx, opts) }),
		collectorFor(cluster.StaleKindEvents, false, snapshot,
			func(c *snap) *[]cluster.Event { return &c.Events },
			func() ([]cluster.Event, error) { return s.kinds.Events.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindJobs, false, snapshot,
			func(c *snap) *[]cluster.Job { return &c.Jobs },
			func() ([]cluster.Job, error) { return s.kinds.Jobs.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindCronJobs, false, snapshot,
			func(c *snap) *[]cluster.CronJob { return &c.CronJobs },
			func() ([]cluster.CronJob, error) { return s.kinds.CronJobs.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindPersistentVolumes, false, snapshot,
			func(c *snap) *[]cluster.PersistentVolume { return &c.PersistentVolumes },
			func() ([]cluster.PersistentVolume, error) { return s.kinds.PersistentVolumes.List(ctx, opts) }),
		collectorFor(cluster.StaleKindPersistentVolumeClaims, false, snapshot,
			func(c *snap) *[]cluster.PersistentVolumeClaim { return &c.PersistentVolumeClaims },
			func() ([]cluster.PersistentVolumeClaim, error) {
				return s.kinds.PersistentVolumeClaims.List(ctx, "", opts)
			}),
		collectorFor(cluster.StaleKindResourceQuotas, false, snapshot,
			func(c *snap) *[]cluster.ResourceQuota { return &c.ResourceQuotas },
			func() ([]cluster.ResourceQuota, error) { return s.kinds.ResourceQuotas.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindLimitRanges, false, snapshot,
			func(c *snap) *[]cluster.LimitRange { return &c.LimitRanges },
			func() ([]cluster.LimitRange, error) { return s.kinds.LimitRanges.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindNetworkPolicies, false, snapshot,
			func(c *snap) *[]cluster.NetworkPolicy { return &c.NetworkPolicies },
			func() ([]cluster.NetworkPolicy, error) { return s.kinds.NetworkPolicies.List(ctx, "", opts) }),
		collectorFor(cluster.StaleKindServiceAccounts, false, snapshot,
			func(c *snap) *[]cluster.ServiceAccount { return &c.ServiceAccounts },
			func() ([]cluster.ServiceAccount, error) { return s.kinds.ServiceAccounts.List(ctx, "", opts) }),
	}
	if s.routeRepo != nil {
		// 对外域名 → 后端（HTTPRoute 与 Ingress 合并）：Master 的路由映射只看 Ingress 时，用 Gateway API 的集群一个域名都认不到
		collectors = append(collectors, collectorFor(cluster.StaleKindRoutes, false, snapshot,
			func(c *snap) *[]cluster.HostRoute { return &c.Routes },
			func() ([]cluster.HostRoute, error) {
				hostBackends, err := s.routeRepo.GetHostBackends(ctx)
				if err != nil {
					return nil, err
				}
				return cluster.HostRoutesFrom(hostBackends), nil
			}))
		// HTTPRoute 对象本身（资源页列出）：读失败时沿用上一次
		collectors = append(collectors, collectorFor(cluster.StaleKindHTTPRoutes, false, snapshot,
			func(c *snap) *[]cluster.HTTPRoute { return &c.HTTPRoutes },
			func() ([]cluster.HTTPRoute, error) { return s.routeRepo.ListHTTPRoutes(ctx) }))
		// Gateway 对象（资源页列出）：没有读权限时标没采到（不算失败、不沿用）；其余读失败时沿用上一次
		collectors = append(collectors, kindCollector{
			kind: cluster.StaleKindGateways,
			collect: func() error {
				gateways, collected, err := s.routeRepo.ListGateways(ctx)
				if err != nil {
					return err
				}
				snapshot.Gateways, snapshot.GatewaysNotCollected = gateways, !collected
				return nil
			},
			reuse: func(previous *cluster.ClusterSnapshot) {
				snapshot.Gateways, snapshot.GatewaysNotCollected = previous.Gateways, previous.GatewaysNotCollected
			},
		})
	}
	if s.argoApps != nil {
		// 没有读权限时报错、沿用上一次；没装 Argo 时为空
		collectors = append(collectors, collectorFor(cluster.StaleKindArgoApps, false, snapshot,
			func(c *snap) *[]cluster.ArgoApp { return &c.ArgoApps },
			func() ([]cluster.ArgoApp, error) { return s.argoApps.List(ctx) }))
	}
	if s.hpas != nil {
		// 读失败（含没有读权限）时报错、记为没采到：Master 据此判「不知道是谁调的」，不当成没有 HPA
		collectors = append(collectors, collectorFor(cluster.StaleKindHPAs, false, snapshot,
			func(c *snap) *[]cluster.HorizontalPodAutoscaler { return &c.HPAs },
			func() ([]cluster.HorizontalPodAutoscaler, error) { return s.hpas.List(ctx) }))
	}
	return collectors
}
