// 编译期核对：每个查询功能域小服务满足对应的子接口，组合后的 *QueryService 满足 Query。
// 放在 service 包里，因为 query 包不能反向引用 service（会成环）
package service

import (
	"AtlHyper/atlhyper_master/api/query"
	incidentsquery "AtlHyper/atlhyper_master/api/query/incidents"
	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
)

var (
	_ QueryK8s             = (*query.K8sQuery)(nil)
	_ QueryResourceDetail  = (*query.ResourceDetailQuery)(nil)
	_ QueryOTel            = (*infraquery.OTelQuery)(nil)
	_ QueryMachines        = (*infraquery.MachineQuery)(nil)
	_ QueryHome            = (*infraquery.HomeQuery)(nil)
	_ QueryMiddleware      = (*infraquery.MiddlewareQuery)(nil)
	_ QueryHistory         = (*query.HistoryQuery)(nil)
	_ QuerySLO             = (*query.SLOQuery)(nil)
	_ QueryAIOps           = (*incidentsquery.AIOpsQuery)(nil)
	_ QueryOverview        = (*query.OverviewQuery)(nil)
	_ QueryAdmin           = (*query.AdminQuery)(nil)
	_ QueryGitHub          = (*query.GitHubQuery)(nil)
	_ QueryUser            = (*query.UserQuery)(nil)
	_ QueryClusterRegistry = (*query.ClusterRegistryQuery)(nil)
	_ QueryNotify          = (*query.NotifyQuery)(nil)
	_ QueryServiceAccounts = (*query.ServiceAccountQuery)(nil)
	_ QueryAbout           = (*query.AboutQuery)(nil)
	_ QueryChanges         = (*query.ChangeQuery)(nil)
	_ QueryServices        = (*servicesquery.ServicesQuery)(nil)
	_ QuerySearch          = (*query.SearchQuery)(nil)
	_ QueryConformance     = (*servicesquery.ConformanceQuery)(nil)
	_ Query                = (*query.QueryService)(nil)
)
