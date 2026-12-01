package k8s

import (
	"context"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
)

var routeLog = logger.Module("RouteRepo")

// routeRepository 路由映射仓库实现
type routeRepository struct {
	client      sdk.K8sClient
	ingressRepo repository.IngressRepository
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
	return BuildRouteMap(r.entries(ctx)), nil
}

// GetHostBackends 域名 → 后端（两类路由资源合并，与 GetServiceHostMap 同一份来源）
func (r *routeRepository) GetHostBackends(ctx context.Context) (map[string][]string, error) {
	return BuildHostBackends(r.entries(ctx)), nil
}

// entries 两类路由资源各自查；一类查不到只记日志（另一类照样可用）
func (r *routeRepository) entries(ctx context.Context) []RouteEntry {
	var entries []RouteEntry

	httpRoutes, err := FetchHTTPRoutes(ctx, r.client.RestConfig())
	if err != nil {
		routeLog.Warn("HTTPRoute 查询失败，只用 Ingress 的路由", "err", err)
	}
	entries = append(entries, httpRoutes...)

	if r.ingressRepo != nil {
		ingresses, ierr := r.ingressRepo.List(ctx, "", model.ListOptions{})
		if ierr != nil {
			routeLog.Warn("Ingress 查询失败", "err", ierr)
		} else {
			entries = append(entries, IngressesToRouteEntries(ingresses)...)
		}
	}
	return entries
}
