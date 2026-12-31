package collectorconfig

import (
	"strings"
	"time"

	"AtlHyper/model_v3/middleware"
)

// 中间件自己的状态：按容器镜像认出 TiDB 一家与 Redis，各起一份接收器去收，装了新的自己加上，没有的不占资源。
//
// 只留点名的几个（model_v3/middleware/metrics.go）。TiDB 一家在抓的那一刻就丢掉不要的：一次有十几万行，不能先收进来。
// 要账号的（PostgreSQL、MySQL、设了密码的 Redis）给了账号才收，见 middleware_accounts.go。
// 没有给密码的 Redis 照样会起一份，每次都收不到、在采集器的日志里记一行；为什么没有由 Station 自己去问（service/middleware）。
const (
	receiverMiddleware    = "receiver_creator/middleware"
	processorMiddleware   = "filter/middleware"
	processorCombine      = "transform/middleware"
	processorMiddlewareID = "resource/middleware"
	extensionPodObserver  = "k8s_observer/pods"

	middlewareInterval = time.Minute
)

// podObserver 发现 Pod 与容器声明的端口，给 receiverMiddleware 用
type podObserver struct {
	AuthType    string `json:"auth_type"`
	ObservePods bool   `json:"observe_pods"`
}

// addMiddleware 单独一条管道：改标签、合并的语句只对这几种做
func addMiddleware(c *config, accounts MiddlewareAccounts) {
	templates := map[string]receiverTemplate{
		"prometheus/tidb": scrapeOwnMetrics(middleware.RoleTiDB,
			keepMatching(middleware.MetricTiDBQueries+";(Query|StmtExecute)|("+anyOf([]string{
				middleware.MetricTiDBConnections, middleware.MetricTiDBErrors, middleware.DurationCount, middleware.DurationSum,
			})+"|"+processMetrics+");.*", labelMetricName, "type"),
			dropMatching("("+middleware.DurationCount+"|"+middleware.DurationSum+");internal", labelMetricName, "sql_type")),
		"prometheus/pd": scrapeOwnMetrics(middleware.RolePD, keepMatching(
			middleware.MetricPDCluster+";("+anyOf([]string{
				middleware.PDCapacity, middleware.PDUsed, middleware.PDStoresUp, middleware.PDStoresDown,
				middleware.PDStoresDisconnected, middleware.PDStoresUnhealthy, middleware.PDStoresLowSpace,
			})+")|"+middleware.MetricPDRegions+";("+middleware.PDRegionsMissingPeer+"|"+middleware.PDRegionsDownPeer+")|("+processMetrics+");.*",
			labelMetricName, "type")),
		"prometheus/tikv": scrapeOwnMetrics(middleware.RoleTiKV, keepMatching(
			middleware.MetricTiKVStore+";("+anyOf([]string{middleware.TiKVCapacity, middleware.TiKVAvailable, middleware.TiKVUsed})+")|("+processMetrics+");.*",
			labelMetricName, "type")),
	}
	accounts.addTo(templates)
	c.Receivers[receiverMiddleware] = receiverCreator{WatchObservers: []string{extensionPodObserver}, Receivers: templates}
	c.Processors[processorMiddleware] = keepMiddleware()
	c.Processors[processorCombine] = combineMiddleware()
	// 容器的编号与镜像由接收器自动带上，查询按 Pod 认，用不到
	c.Processors[processorMiddlewareID] = resourceProcessor{Attributes: []attributeAction{
		{Key: "service.name", Value: middleware.JobName, Action: "upsert"},
		{Key: "container.id", Action: "delete"}, {Key: "container.image.name", Action: "delete"},
	}}
	c.Extensions[extensionPodObserver] = podObserver{AuthType: authServiceAccount, ObservePods: true}
	c.Service.Extensions = append(c.Service.Extensions, extensionPodObserver)
	c.Service.Pipelines["metrics/middleware"] = pipeline{
		Receivers:  []string{receiverMiddleware},
		Processors: []string{processorMemory, processorUnwritable, processorMiddleware, processorCombine, processorMiddlewareID, processorResource},
		Exporters:  []string{exporterClickHouseMetrics},
	}
}

// discoveredEndpoint 反引号里的由 receiver_creator 换成那个 Pod 的 地址:端口
const discoveredEndpoint = "`endpoint`"

const processMetrics = middleware.MetricMemory + "|" + middleware.MetricStartedAt

// scrapeOwnMetrics 抓这个角色自己公布的 /metrics，只留 keep 说的
func scrapeOwnMetrics(role string, keep ...relabelRule) receiverTemplate {
	return receiverTemplate{
		Rule: literal(middleware.RuleOf(role).Expression()),
		Config: scrape(scrapeJob{
			JobName:       middleware.JobName,
			Interval:      shortDuration(middlewareInterval),
			Static:        []staticTarget{{Targets: []string{discoveredEndpoint}}},
			MetricRelabel: keep,
		}),
	}
}

// redisReceive 官方的 redis 接收器：每次要一遍 INFO
type redisReceive struct {
	Endpoint           string             `json:"endpoint"`
	CollectionInterval string             `json:"collection_interval"`
	Metrics            map[string]enabled `json:"metrics"`
}

type enabled struct {
	Enabled bool `json:"enabled"`
}

// keepMiddleware Redis 接收器默认报三十来个，只留用得到的；抓取自带的只留 up
func keepMiddleware() metricFilter {
	names := []string{
		middleware.MetricUp, middleware.MetricMemory, middleware.MetricStartedAt,
		middleware.MetricTiDBConnections, middleware.MetricTiDBQueries, middleware.MetricTiDBErrors, middleware.MetricTiDBDuration,
		middleware.MetricPDCluster, middleware.MetricPDRegions, middleware.MetricTiKVStore,
		middleware.MetricRedisUptime, middleware.MetricRedisConnections, middleware.MetricRedisRejected,
		middleware.MetricRedisMemory, middleware.MetricRedisMaxMemory, middleware.MetricRedisCommands,
		middleware.MetricRedisHits, middleware.MetricRedisMisses, middleware.MetricRedisEvicted,
		middleware.MetricPostgresBackends, middleware.MetricPostgresCommits, middleware.MetricPostgresRollbacks, middleware.MetricPostgresSize,
		middleware.MetricPostgresBlocksHit, middleware.MetricPostgresBlocksRead, middleware.MetricPostgresDeadlocks,
		middleware.MetricMySQLThreads, middleware.MetricMySQLQueries, middleware.MetricMySQLSlow,
		middleware.MetricMySQLBufferUsed, middleware.MetricMySQLBufferLimit, middleware.MetricMySQLUptime,
	}
	return metricFilter{ErrorMode: ignoreErrors, Conditions: []string{`metric.name != "` + strings.Join(names, `" and metric.name != "`) + `"`}}
}

// combineMiddleware TiDB 按库、资源组、语句种类各数一条，一直开着会越来越多：合成用得到的那几条
func combineMiddleware() transform {
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{
			// planner:1054 → planner：错误码有几百种，前半段是哪一层报的，十来种
			`replace_pattern(attributes["type"], ":.*", "") where metric.name == "` + middleware.MetricTiDBErrors + `"`,
		}},
		{Context: "metric", Statements: []string{
			sumOver(middleware.MetricTiDBErrors, "type"),
			sumOver(middleware.MetricTiDBQueries, "result"),
			sumAll(middleware.MetricTiDBConnections),
			sumAll(middleware.MetricTiDBDuration),
		}},
	}}
}

// sumAll 不分标签，全部加起来
func sumAll(metric string) string {
	return `aggregate_on_attributes("sum", []) where name == "` + metric + `"`
}
