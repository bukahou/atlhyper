package gateway

import (
	"AtlHyper/atlhyper_master/api/gateway/handler"
	changesHandler "AtlHyper/atlhyper_master/api/gateway/handler/changes"
	observeHandler "AtlHyper/atlhyper_master/api/gateway/handler/observe"
	servicesHandler "AtlHyper/atlhyper_master/api/gateway/handler/services"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/changes/releasecompare"
)

// registerServiceRoutes 服务：清单、详情与依赖图，发布前后的对比，接入体检，剖析
func (r *Router) registerServiceRoutes(observeH *observeHandler.ObserveHandler) {
	servicesH := servicesHandler.NewServicesHandler(r.service, observeH) // 顶栏选了别的时间窗时按窗口现查（与链路页同一套）
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services", handler.WithFromTo(servicesH.List))
	r.route(mGet, pAPMSummaryRead, "/api/v2/observe/services/directory", servicesH.Directory)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services/map", handler.WithFromTo(servicesH.Map))
	// 配置页签给环境变量：字面值按 workload.env.read 裁剪（与资源抽屉同一个中间件）
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services/{namespace}/{name}", middleware.RedactEnvValues(middleware.PermWorkloadEnvRead, handler.WithFromTo(servicesH.Detail)))
	// 服务详情图上的发布标记与前后对比（按时间窗现查服务统计，与上面同一条查询通道与缓存）
	releases := releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: r.service, Changes: r.service, APM: observeH.APMQuerier()})
	releasesH := changesHandler.NewServiceReleasesHandler(releases)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services/{namespace}/{name}/releases", handler.WithFromTo(releasesH.List))
	// 接入体检：报了 / 缺了是约定名（0 级）；「收到了但不认识的名字」与链路属性同级（traces.read），在 handler 里裁剪
	conformanceH := servicesHandler.NewConformanceHandler(r.service, r.conformanceRecheck)
	r.route(mGet, pAPMSummaryRead, "/api/v2/observe/services/{namespace}/{name}/conformance", conformanceH.Service)
	r.agentRoute(mPost, pTracesRead, "/api/v2/observe/services/{namespace}/{name}/conformance/recheck", conformanceH.Recheck)
	r.route(mGet, pAPMSummaryRead, "/api/v2/observe/conformance", conformanceH.List)
	profilesH := servicesHandler.NewProfilesHandler(r.profiles)
	r.route(mGet, pAPMSummaryRead, "/api/v2/profiles/targets", profilesH.Targets)
	r.route(mGet, pProfilesRead, "/api/v2/profiles", profilesH.List)
	r.route(mGet, pProfilesRead, "/api/v2/profiles/{id}", profilesH.Get)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/profiles", "create", "profile", profilesH.Capture)
}
