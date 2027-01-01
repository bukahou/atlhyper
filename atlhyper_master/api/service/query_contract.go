// 编译期核对：每个查询功能域小服务满足对应的子接口，组合后的 *QueryService 满足 Query。
// 放在 service 包里，因为 query 包不能反向引用 service（会成环）
package service

import (
	"AtlHyper/atlhyper_master/api/query"
	incidentsquery "AtlHyper/atlhyper_master/api/query/incidents"
	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	resourcesquery "AtlHyper/atlhyper_master/api/query/resources"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
)

var (
	_ QueryK8s             = (*resourcesquery.K8sQuery)(nil)
	_ QueryResourceDetail  = (*resourcesquery.ResourceDetailQuery)(nil)
	_ QueryOTel            = (*infraquery.OTelQuery)(nil)
	_ QueryMachines        = (*infraquery.MachineQuery)(nil)
	_ QueryHome            = (*infraquery.HomeQuery)(nil)
	_ QueryMiddleware      = (*infraquery.MiddlewareQuery)(nil)
	_ QueryHistory         = (*query.HistoryQuery)(nil)
	_ QuerySLO             = (*query.SLOQuery)(nil)
	_ QueryAIOps           = (*incidentsquery.AIOpsQuery)(nil)
	_ QueryOverview        = (*query.OverviewQuery)(nil)
	_ QueryAdmin           = (*settingsquery.AdminQuery)(nil)
	_ QueryGitHub          = (*settingsquery.GitHubQuery)(nil)
	_ QueryUser            = (*settingsquery.UserQuery)(nil)
	_ QueryClusterRegistry = (*settingsquery.ClusterRegistryQuery)(nil)
	_ QueryNotify          = (*settingsquery.NotifyQuery)(nil)
	_ QueryServiceAccounts = (*settingsquery.ServiceAccountQuery)(nil)
	_ QueryAbout           = (*settingsquery.AboutQuery)(nil)
	_ QueryChanges         = (*query.ChangeQuery)(nil)
	_ QueryServices        = (*servicesquery.ServicesQuery)(nil)
	_ QuerySearch          = (*resourcesquery.SearchQuery)(nil)
	_ QueryConformance     = (*servicesquery.ConformanceQuery)(nil)
	_ Query                = (*query.QueryService)(nil)
)
