package k8s

import (
	"context"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

// routeRepository 路由映射仓库实现
type routeRepository struct {
	client        sdk.K8sClient
	ingressRepo   repository.IngressRepository
	serviceRepo   repository.ServiceRepository
	ingressRoutes *ingressRouteReader
	gateways      gatewayLister
	*backendNameSource
}

// NewRouteRepository 创建路由映射仓库；serviceRepo 只在对入口后端的名字时用
func NewRouteRepository(client sdk.K8sClient, ingressRepo repository.IngressRepository, serviceRepo repository.ServiceRepository) repository.RouteRepository {
	r := &routeRepository{client: client, ingressRepo: ingressRepo, serviceRepo: serviceRepo, ingressRoutes: newIngressRouteReader()}
	r.backendNameSource = newBackendNameSource(r.readBackendNames)
	return r
}

// GetServiceHostMap 汇总三类路由资源（HTTPRoute、Ingress、Traefik 的 IngressRoute），产出 serviceKey → 域名。
// 几类并存时合并 —— 换入口的过渡期会同时存在。
func (r *routeRepository) GetServiceHostMap(ctx context.Context) (map[string]string, error) {
	entries, err := r.entries(ctx)
	if err != nil {
		return nil, err
	}
	return BuildRouteMap(entries), nil
}

// GetHostBackends 域名 → 后端（几类路由资源合并，与 GetServiceHostMap 同一份来源）
func (r *routeRepository) GetHostBackends(ctx context.Context) (map[string][]string, error) {
	entries, err := r.entries(ctx)
	if err != nil {
		return nil, err
	}
	return BuildHostBackends(entries), nil
}

// ProbeHosts 见 RouteRepository。Gateway 只在有 HTTPRoute 时读；没有读权限、读失败都算分不清
func (r *routeRepository) ProbeHosts(ctx context.Context) (map[string]bool, error) {
	entries, err := r.entries(ctx)
	if err != nil {
		return nil, err
	}
	var gateways []cluster.Gateway
	if slices.ContainsFunc(entries, func(e RouteEntry) bool { return len(e.Parents) > 0 }) {
		if gateways, _, err = r.ListGateways(ctx); err != nil {
			gatewayLog.Warn("读 Gateway 失败，这一次分不清哪些域名没有 TLS，照旧按 https 探测", "err", err)
		}
	}
	return PlainHTTPHosts(entries, gateways), nil
}

// ListHTTPRoutes 集群里的 HTTPRoute 对象（资源页列出）；没装 Gateway API 时为空
func (r *routeRepository) ListHTTPRoutes(ctx context.Context) ([]cluster.HTTPRoute, error) {
	return FetchHTTPRouteObjects(ctx, r.client.RestConfig())
}

// ListGateways 集群里的 Gateway 对象（资源页列出）；没有读权限时 collected = false（隔一阵提醒一次，不每轮报错）
func (r *routeRepository) ListGateways(ctx context.Context) ([]cluster.Gateway, bool, error) {
	return r.gateways.list(ctx, r.client.RestConfig())
}

// routes 集群里的各类路由，原样
type routes struct {
	http      []unstructured.Unstructured
	ingresses []cluster.Ingress
	traefik   []ingressRoute
}

// readRoutes 几类都读（没装的为空，不算出错）。任一类查询出错就返回错误：
// 少了一类的路由是不完整的，交出去会让探测目标、路由映射少掉一批域名；调用方各自沿用上一次
func (r *routeRepository) readRoutes(ctx context.Context) (routes, error) {
	var out routes
	var err error
	if cfg := r.client.RestConfig(); cfg != nil {
		dyn, err := dynamic.NewForConfig(cfg)
		if err != nil {
			return out, fmt.Errorf("create dynamic client: %w", err)
		}
		if out.http, err = listHTTPRoutes(ctx, dyn); err != nil {
			return out, fmt.Errorf("读 HTTPRoute: %w", err)
		}
		if out.traefik, err = r.ingressRoutes.list(ctx, dyn); err != nil {
			return out, fmt.Errorf("读 IngressRoute: %w", err)
		}
	}
	if r.ingressRepo != nil {
		if out.ingresses, err = r.ingressRepo.List(ctx, "", model.ListOptions{}); err != nil {
			return out, fmt.Errorf("读 Ingress: %w", err)
		}
	}
	return out, nil
}

// entries 几类路由归成一种形态
func (r *routeRepository) entries(ctx context.Context) ([]RouteEntry, error) {
	all, err := r.readRoutes(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]RouteEntry, 0, len(all.http))
	for i := range all.http {
		entries = append(entries, httpRouteToEntry(&all.http[i]))
	}
	entries = append(entries, IngressesToRouteEntries(all.ingresses)...)
	for _, route := range all.traefik {
		entries = append(entries, route.entries()...)
	}
	return entries, nil
}

// readBackendNames 见 repository.BackendNameSource
func (r *routeRepository) readBackendNames(ctx context.Context) (repository.BackendNames, error) {
	all, err := r.readRoutes(ctx)
	if err != nil {
		return nil, err
	}
	services, err := r.serviceRepo.List(ctx, "", model.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("读 Service: %w", err)
	}
	http := make([]httpRouteBackends, 0, len(all.http))
	for i := range all.http {
		http = append(http, backendsOfHTTPRoute(&all.http[i]))
	}
	return newTraefikNames(services, all.ingresses, all.traefik, http), nil
}
