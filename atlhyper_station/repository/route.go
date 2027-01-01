package repository

import (
	"context"

	"AtlHyper/model_v3/cluster"
)

// RouteRepository 路由映射仓库 —— 后端服务 → 对外域名
//
// 数据源是集群里的路由资源：Gateway API HTTPRoute、原生 Ingress、Traefik 的 IngressRoute，几种合并。
//
// 存在理由: SLO 的 displayName 要显示真实域名，但各 ingress 实现的【指标】
// 都不带域名维度（实测 Envoy 无 vhost 统计、Hubble 无 host label）。
type RouteRepository interface {
	// 入口指标里没带命名空间的后端名，按同一份路由与集群里的 Service 对回去
	BackendNameSource

	// GetServiceHostMap 返回 "namespace/service" → 域名（多域名以 ", " 连接）。
	GetServiceHostMap(ctx context.Context) (map[string]string, error)

	// GetHostBackends 返回对外域名 → 它转给的后端 "namespace/service"（去重；没有后端的域名对应空切片）。
	// SLO 扣除探测请求时按它对上入口
	GetHostBackends(ctx context.Context) (map[string][]string, error)

	// ProbeHosts 对外域名（没有后端的也列，与 GetHostBackends 同一份来源）→ 路由资源里是不是只有不加密的入口。
	// 有 TLS、或分不清时为 false。外部探测的目标就是这些域名
	ProbeHosts(ctx context.Context) (map[string]bool, error)

	// ListHTTPRoutes 集群里的 HTTPRoute 对象（资源页列出）；没装 Gateway API 时为空
	ListHTTPRoutes(ctx context.Context) ([]cluster.HTTPRoute, error)

	// ListGateways 集群里的 Gateway 对象（资源页列出）；没装 Gateway API 时为空。
	// collected = false：Agent 没有读权限，这一类没采到（不算出错）
	ListGateways(ctx context.Context) (gateways []cluster.Gateway, collected bool, err error)
}
