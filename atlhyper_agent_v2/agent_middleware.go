package atlhyper_agent_v2

import (
	chquery "AtlHyper/atlhyper_agent_v2/repository/ch/query"
	redisrepo "AtlHyper/atlhyper_agent_v2/repository/redis"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/atlhyper_agent_v2/service"
	middlewaresvc "AtlHyper/atlhyper_agent_v2/service/middleware"
)

// watchMiddleware client 为 nil 是没有接存监控数据的库：照样认得出有哪几套，写明没有在收
func watchMiddleware(client sdk.ClickHouseClient, scraping bool) service.MiddlewareWatcher {
	if client == nil {
		return middlewaresvc.NewWatcher(nil, redisrepo.NewInfoRepository(), false)
	}
	return middlewaresvc.NewWatcher(chquery.NewMiddlewareRepository(client), redisrepo.NewInfoRepository(), scraping)
}
