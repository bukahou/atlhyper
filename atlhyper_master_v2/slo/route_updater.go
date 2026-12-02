// Package slo SLO 路由映射更新器
//
// route_updater.go - 从 ClusterSnapshot 的 Ingress 资源自动构建路由映射
//
// 解析 K8s Ingress 的 Host + Backend Service，生成 ServiceKey → Domain 映射，
// 写入 slo_route_mapping 表，供 DomainsV2 API 按真实域名分组展示。
package slo

import (
	"context"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

var routeLog = logger.Module("SLORoute")

// RouteUpdater SLO 路由映射更新器
type RouteUpdater struct {
	sloRepo database.SLORepository
}

// NewRouteUpdater 创建路由映射更新器
func NewRouteUpdater(sloRepo database.SLORepository) *RouteUpdater {
	return &RouteUpdater{sloRepo: sloRepo}
}

// Sync 同步指定集群的路由映射：快照里的路由（HTTPRoute 与 Ingress 合并）与 Ingress 规则
func (u *RouteUpdater) Sync(store datahub.Store, clusterID string) error {
	snapshot, err := store.GetSnapshot(clusterID)
	if err != nil {
		return err
	}
	if snapshot == nil {
		return nil
	}

	u.syncSnapshot(context.Background(), clusterID, snapshot)
	return nil
}

// syncSnapshot 先按快照里的路由认域名（Gateway API 的集群只有这一份），再写 Ingress 规则：
// 同一域名、同一路径时 Ingress 那条（带路径、端口、名字）后写、覆盖
func (u *RouteUpdater) syncSnapshot(ctx context.Context, clusterID string, snapshot *cluster.ClusterSnapshot) {
	u.syncFromRoutes(ctx, clusterID, snapshot.Routes)
	u.syncFromIngresses(ctx, clusterID, snapshot)
}

// syncFromRoutes 每个域名一条（路径记作 /，后端取排序后的第一个）：路由映射表一个域名一个路径只存一条；
// 同一域名的其余后端，SLO 入口按 Agent 填的域名（DisplayName）照样对得上
func (u *RouteUpdater) syncFromRoutes(ctx context.Context, clusterID string, routes []cluster.HostRoute) {
	now := time.Now()
	for _, r := range routes {
		if r.Host == "" || len(r.Backends) == 0 {
			continue
		}
		ns, name, ok := strings.Cut(r.Backends[0], "/")
		if !ok {
			continue
		}
		if err := u.sloRepo.UpsertRouteMapping(ctx, &database.SLORouteMapping{
			ClusterID:   clusterID,
			Domain:      r.Host,
			PathPrefix:  "/",
			Namespace:   ns,
			TLS:         true, // HTTPRoute 不带 TLS 信息；与按服务键分组时的入口同样按有 TLS 记
			ServiceKey:  slomodel.ServiceKey(ns, name),
			ServiceName: name,
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			routeLog.Error("更新路由映射失败", "cluster", clusterID, "domain", r.Host, "err", err)
		}
	}
}

// syncFromIngresses 从 K8s Ingress 资源构建路由映射
// Ingress Rule: Host + Path → Backend Service (name + port)
// ServiceKey 与 Agent 上报的 SLO 数据同一格式（model_v3/slo.ServiceKey）
func (u *RouteUpdater) syncFromIngresses(ctx context.Context, clusterID string, snapshot *cluster.ClusterSnapshot) {
	now := time.Now()
	count := 0

	for _, ing := range snapshot.Ingresses {
		ns := ing.Summary.Namespace
		ingressName := ing.Summary.Name
		tls := ing.Summary.TLSEnabled

		for _, rule := range ing.Spec.Rules {
			if rule.Host == "" {
				continue
			}
			for _, path := range rule.Paths {
				if path.Backend == nil || path.Backend.Service == nil {
					continue
				}
				svc := path.Backend.Service
				port := int(svc.PortNumber)
				serviceKey := slomodel.ServiceKey(ns, svc.Name)

				if err := u.sloRepo.UpsertRouteMapping(ctx, &database.SLORouteMapping{
					ClusterID:   clusterID,
					Domain:      rule.Host,
					PathPrefix:  path.Path,
					IngressName: ingressName,
					Namespace:   ns,
					TLS:         tls,
					ServiceKey:  serviceKey,
					ServiceName: svc.Name,
					ServicePort: port,
					CreatedAt:   now,
					UpdatedAt:   now,
				}); err != nil {
					routeLog.Error("更新路由映射失败", "cluster", clusterID, "domain", rule.Host, "err", err)
				} else {
					count++
				}
			}
		}
	}

	if count > 0 {
		routeLog.Debug("路由映射同步完成", "cluster", clusterID, "count", count)
	}
}
