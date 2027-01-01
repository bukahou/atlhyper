package atlhyper_station

import (
	"AtlHyper/atlhyper_station/config"
	middlewarequery "AtlHyper/atlhyper_station/repository/ch/query/middleware"
	redisrepo "AtlHyper/atlhyper_station/repository/redis"
	"AtlHyper/atlhyper_station/repository/sqldb"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/atlhyper_station/service"
	middlewaresvc "AtlHyper/atlhyper_station/service/middleware"
	"AtlHyper/common/selfresource"
)

// watchMiddleware client 为 nil 是没有接存监控数据的库：照样认得出有哪几套，写明没有在收
func watchMiddleware(client sdk.ClickHouseClient, scraping bool, accounts middlewaresvc.AccountsAt) service.MiddlewareWatcher {
	if client == nil {
		return middlewaresvc.NewWatcher(nil, redisrepo.NewInfoRepository(), sqldb.NewStatusRepository(), accounts, false)
	}
	return middlewaresvc.NewWatcher(middlewarequery.NewMiddlewareRepository(client), redisrepo.NewInfoRepository(), sqldb.NewStatusRepository(), accounts, scraping)
}

func middlewareAccounts(cfg *config.AppConfig) middlewaresvc.AccountsAt {
	return middlewaresvc.AccountsAt{Dir: cfg.ClickHouse.MiddlewareAccountsDir, Reloads: cfg.ClickHouse.CollectorReloadsAccounts, Namespace: selfresource.K8sNamespaceOr(cfg.Agent.PodNamespace), PodName: cfg.Agent.PodName}
}
