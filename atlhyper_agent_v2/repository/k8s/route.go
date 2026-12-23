package k8s

import (
	"context"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
)

// routeRepository 路由映射仓库实现
type routeRepository struct {
	client      sdk.K8sClient
	ingressRepo repository.IngressRepository
	gateways    gatewayLister
}

// NewRouteRepository 创建路由映射仓库
func NewRouteRepository(client sdk.K8sClient, ingressRepo repository.IngressRepository) repository.RouteRepository {
	return &routeRepository{client: client, ingressRepo: ingressRepo}
}

// GetServiceHostMap 汇总两类标准路由资源，产出 serviceKey → 域名。
//
// 优先 Gateway API HTTPRoute（本集群使用），未装则退回原生 Ingress。
// 两者并存时合并 —— 迁移过渡期可能同时存在。
func (r *routeRepository) GetServiceHostMap(ctx context.Context) (map[string]string, error) {
	entries, err := r.entries(ctx)
	if err != nil {
		return nil, err
	}
	return BuildRouteMap(entries), nil
}

// GetHostBackends 域名 → 后端（两类路由资源合并，与 GetServiceHostMap 同一份来源）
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

// entries 两类路由资源合并（没装 Gateway API 不算出错）。任一类查询出错就返回错误：
// 少了一类的路由是不完整的，交出去会让探测目标、路由映射少掉一批域名；调用方各自沿用上一次
func (r *routeRepository) entries(ctx context.Context) ([]RouteEntry, error) {
	httpRoutes, err := FetchHTTPRoutes(ctx, r.client.RestConfig())
	if err != nil {
		return nil, fmt.Errorf("读 HTTPRoute: %w", err)
	}
	entries := append([]RouteEntry{}, httpRoutes...)
	if r.ingressRepo != nil {
		ingresses, err := r.ingressRepo.List(ctx, "", model.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("读 Ingress: %w", err)
		}
		entries = append(entries, IngressesToRouteEntries(ingresses)...)
	}
	return entries, nil
}
