// Package slo SLO 路由映射更新器
//
// route_updater.go - 从 ClusterSnapshot 的路由（HTTPRoute 与 Ingress 合并）与 Ingress 资源自动构建路由映射
//
// 一个域名背后的每个后端一条（Ingress 再按路径分），写入 slo_route_mapping 表，
// 供 DomainsV2 API 按真实域名分组、按域名合并后端的读数。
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

// syncSnapshot 按快照里的路由（Gateway API 的集群只有这一份）与 Ingress 规则算出这一轮该有的映射（见 desiredMappings），与表里的不一样的才写：
// 每收一份快照来一次，几秒一次，内容几乎不变；都写的话，主控的库写得最多的就是它。
// 之后删掉表里这一轮没出现的（域名或后端从路由、Ingress 里删掉了）；路由或 Ingress 这一轮没采到时不删
func (u *RouteUpdater) syncSnapshot(ctx context.Context, clusterID string, snapshot *cluster.ClusterSnapshot) {
	stored, err := u.sloRepo.GetAllRouteMappings(ctx, clusterID)
	if err != nil {
		routeLog.Error("读路由映射失败，这一轮不更新", "cluster", clusterID, "err", err)
		return
	}
	known := make(map[routeKey]*database.SLORouteMapping, len(stored))
	for _, m := range stored {
		if m != nil {
			known[keyOf(m)] = m
		}
	}
	seen := map[routeKey]bool{}
	for _, m := range desiredMappings(clusterID, snapshot, time.Now()) {
		seen[keyOf(m)] = true // 写失败也留着：这一条还在路由里
		if sameMapping(known[keyOf(m)], m) {
			continue
		}
		if err := u.sloRepo.UpsertRouteMapping(ctx, m); err != nil {
			routeLog.Error("更新路由映射失败", "cluster", clusterID, "domain", m.Domain, "err", err)
		}
	}
	if routesStale(snapshot) {
		return
	}
	u.removeUnseen(ctx, clusterID, stored, seen)
}

// sameMapping 除了编号与时间，两条说的是不是一回事
func sameMapping(stored, wanted *database.SLORouteMapping) bool {
	if stored == nil {
		return false
	}
	a, b := *stored, *wanted
	a.ID, a.CreatedAt, a.UpdatedAt = b.ID, b.CreatedAt, b.UpdatedAt
	return a == b
}

// routeKey 路由映射表的一条（集群内按域名 + 路径 + 后端唯一）
type routeKey struct{ domain, path, serviceKey string }

func keyOf(m *database.SLORouteMapping) routeKey {
	return routeKey{m.Domain, m.PathPrefix, m.ServiceKey}
}

// routesStale 本轮路由或 Ingress 没采到（快照里是沿用的旧数据或留空），不能据此判断哪些域名没了
func routesStale(snapshot *cluster.ClusterSnapshot) bool {
	for _, k := range snapshot.StaleKinds {
		if k.Kind == staleRoutes || k.Kind == staleIngresses {
			return true
		}
	}
	return false
}

// 采集器类别名（与 Agent 的 collectorFor 一致）
const (
	staleRoutes    = "routes"
	staleIngresses = "ingresses"
)

// removeUnseen 删掉这个集群里本轮没写到的映射
func (u *RouteUpdater) removeUnseen(ctx context.Context, clusterID string, stored []*database.SLORouteMapping, seen map[routeKey]bool) {
	for _, m := range stored {
		if m == nil || seen[keyOf(m)] {
			continue
		}
		if err := u.sloRepo.DeleteRouteMapping(ctx, clusterID, m.Domain, m.PathPrefix, m.ServiceKey); err != nil {
			routeLog.Error("删除路由映射失败", "cluster", clusterID, "domain", m.Domain, "err", err)
			continue
		}
		routeLog.Info("路由里已经没有这个域名或后端，删掉映射", "cluster", clusterID, "domain", m.Domain, "path", m.PathPrefix, "service", m.ServiceKey)
	}
}

// desiredMappings 这一轮该有的映射：先是快照里的路由来的（路径记作 /），再是 Ingress 规则来的（带路径、端口、名字）。
//
// 路由来的：Ingress 规则里没出现的域名（只有 HTTPRoute）每个后端一条；Ingress 规则里出现的域名只取排序后的第一个后端，
// 且 Ingress 在这个域名有 / 路径时由 Ingress 的那条顶替。Ingress 域名不全取，是因为旧版 Agent 合并路由时把一个 Ingress 对象的
// 每个域名都配上这个对象的全部后端（现在每个域名只配自己的，见 cluster.IngressHostBackends），全取会把别的域名的后端并进这个入口；
// 这类域名的后端以 Ingress 规则为准。
// Ingress 来的：同一域名同一路径按 Ingress 的语义只有一个后端，几条重复时取最后一条
func desiredMappings(clusterID string, snapshot *cluster.ClusterSnapshot, now time.Time) []*database.SLORouteMapping {
	ingress, ingressHosts := ingressMappings(clusterID, snapshot.Ingresses, now)
	ingressAt := make(map[[2]string]bool, len(ingress))
	for _, m := range ingress {
		ingressAt[[2]string{m.Domain, m.PathPrefix}] = true
	}
	var out []*database.SLORouteMapping
	for _, r := range snapshot.Routes {
		if r.Host == "" || len(r.Backends) == 0 || ingressAt[[2]string{r.Host, "/"}] {
			continue
		}
		backends := r.Backends
		if ingressHosts[r.Host] {
			backends = backends[:1]
		}
		for _, b := range backends {
			ns, name, ok := strings.Cut(b, "/")
			if !ok {
				continue
			}
			out = append(out, &database.SLORouteMapping{
				ClusterID:   clusterID,
				Domain:      r.Host,
				PathPrefix:  "/",
				Namespace:   ns,
				TLS:         true, // HTTPRoute 不带 TLS 信息；与按服务键分组时的入口同样按有 TLS 记
				ServiceKey:  slomodel.ServiceKey(ns, name),
				ServiceName: name,
				CreatedAt:   now,
				UpdatedAt:   now,
			})
		}
	}
	return append(out, ingress...)
}

// ingressMappings 从 K8s Ingress 资源构建路由映射（Host + Path → Backend Service (name + port)），
// 同一域名同一路径只留最后一条；另交回 Ingress 规则里出现过的域名（有没有后端都算）。
// ServiceKey 与 Agent 上报的 SLO 数据同一格式（model_v3/slo.ServiceKey）
func ingressMappings(clusterID string, ingresses []cluster.Ingress, now time.Time) ([]*database.SLORouteMapping, map[string]bool) {
	hosts := map[string]bool{}
	index := map[[2]string]int{}
	var out []*database.SLORouteMapping
	for _, ing := range ingresses {
		for _, rule := range ing.Spec.Rules {
			if rule.Host == "" {
				continue
			}
			hosts[rule.Host] = true
			for _, path := range rule.Paths {
				if path.Backend == nil || path.Backend.Service == nil {
					continue
				}
				svc := path.Backend.Service
				m := &database.SLORouteMapping{
					ClusterID:   clusterID,
					Domain:      rule.Host,
					PathPrefix:  path.Path,
					IngressName: ing.Summary.Name,
					Namespace:   ing.Summary.Namespace,
					TLS:         ing.Summary.TLSEnabled,
					ServiceKey:  slomodel.ServiceKey(ing.Summary.Namespace, svc.Name),
					ServiceName: svc.Name,
					ServicePort: int(svc.PortNumber),
					CreatedAt:   now,
					UpdatedAt:   now,
				}
				at := [2]string{rule.Host, path.Path}
				if i, dup := index[at]; dup {
					out[i] = m
					continue
				}
				index[at] = len(out)
				out = append(out, m)
			}
		}
	}
	return out, hosts
}
