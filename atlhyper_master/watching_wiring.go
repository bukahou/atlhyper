// watching_wiring.go 装配主控：告警条件、容量、错误合并、按需剖析与复盘。

package atlhyper_master

import (
	"time"

	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/middleware/middlewaretroubles"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/atlhyper_master/shared/codeframe"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
)

// conditionHistoryTimeout 告警条件回放时，每条历史查询指令最多等多久（7 天的历史在 ClickHouse 里聚合）
const conditionHistoryTimeout = 30 * time.Second

// watchingParts 一直盯着、够条件就开事件的几样，与事件开了之后跟着做的（剖析、复盘）
type watchingParts struct {
	conditions     *alertcond.Service
	health         *hosthealth.Book
	capacity       *capacity.Service
	errorGroups    *errorgroups.Service
	platformHealth *platformhealth.Service
	profiles       *profiles.Service
	profileHints   *actions.ProfileSuggester
	postmortems    *postmortem.Service
}

// newWatching 造好一样就接上它要的与要它的（引擎、调查、方案）；复盘最后造，订阅排在调查与剖析建议之后
func newWatching(cfg *config.AppConfig, data storageParts, outside *machines.Service, detection *wiring.Detection, reads stationReadParts, investigating investigatingParts) watchingParts {
	// 告警条件：用户定的线，过线并持续够久就经引擎开立事件（与系统发现的事件走同一条路）
	conditions := alertcond.NewConditionService(data.db.AlertConditions, detection.Engine, data.store)
	detection.Engine.SetConditionClearing(conditions)              // 条件与自带检测开的事件「已回落、确认中」与状态机的同一个判断（事件页、通知、自动调查）
	conditions.SetHistory(reads.commands, conditionHistoryTimeout) // 回放「过去 7 天会触发几次」经 Agent 查历史
	conditions.SetProbes(reads.probes)                             // 探测条件：各域名的最新状态与回放用的分桶结果
	conditions.SetExpected(detection.Engine)                       // 要开事件时，先问是不是计划内的中断
	conditions.SetMachines(outside)                                // 自带检测「机器没有声音了」
	conditions.SetDetectors(detection.Detectors, data.store)       // 自带检测「从外面打不开」「证书快到期」：按路由里的域名各一条隐含的条件，开事件
	// 容量：几小时算一次多久用完、申请的和实际用的；「生成方案」交给方案服务
	health := hosthealth.NewBook(data.store, data.db.CapacityResult)
	capacitySvc := capacity.NewCapacityService(data.db.CapacityResult, reads.commands, data.store, data.store, investigating.planner, detection.Engine, capacity.Config{Params: model.DefaultCapacityParams()})
	capacitySvc.SetEarlierDays(reads.hourStats)
	wireObjectDetectors(conditions, capacitySvc, health, outside, data.store, data.db.Settings)
	// 错误合并：每分钟经 Agent 查一次刚过去那一段的分组计数，记下每一种与每一回
	errorGroups := errorgroups.NewErrorGroupService(data.db.ErrorGroups, reads.commands, data.store, detection.Engine, data.store)
	errorGroups.ShareQueries(reads.queries)
	conditions.SetErrors(errorGroups)      // 错误条件：每分钟刷新的次数留在内存里按时间段数，回放按 5 分钟一格取历史
	conditions.SetErrorBriefs(errorGroups) // 错误条件盯的是哪一种（服务、类型、操作）：事件详情与调查的上下文写出来
	errorGroups.SetWatchers(conditions)    // 错误分组反查盯着它的条件开的事件
	investigating.enricher.SetConditionTargets(conditions)
	investigating.enricher.SetProbeTargets(reads.probes) // 自带检测开的事件：检测目标的路径、期望与门槛进调查的上下文
	platformHealth := platformhealth.NewService(detection.PlatformTracker, detection.Engine)
	investigating.enricher.SetPlatformHealth(platformHealth) // 节点与入口的事件：集群底层的四行进调查的上下文
	investigating.enricher.SetEntryPaths(reads.entryPaths)   // 入口事件：从外面到入口经过的组件（自动推的与声明的）进调查的上下文

	// 按需剖析：帧的归属与错误合并的堆栈同一份规则（codeframe）
	profileSvc := profiles.NewProfileService(data.db.Profile, reads.commands, data.store, profiles.Classifier{
		ClassOf: func(function, file string) string { return string(codeframe.ClassOf(function, file)) },
		IsWait:  codeframe.IsWaitFunction,
	})
	investigating.planner.SetProfiles(profileSvc) // 抓剖析的方案批准后经它抓，结果按 plan:<编号> 挂回方案
	// 事件升级、复发时判「服务慢而 CPU 不高」，满足就建议抓一次协程剖析（建方案；回调只入队）
	profileHints := actions.NewProfileSuggester(investigating.planner, actions.ProfileSuggestDeps{Policy: investigating.autonomy, Signals: data.db.AIOpsIncident,
		Snapshots: data.store, Targets: profileSvc, Baselines: detection.Engine})
	detection.Engine.SubscribeTransitions(profileHints.OnTransition)
	// 复盘：升级过的事件恢复时补记录，按档位用分析模型自动起草
	postmortems := postmortem.NewPostmortemService(postmortem.Deps{Repo: data.db.Postmortems, Incidents: detection.Engine, Deliveries: data.db.NotifyDelivery,
		Users: data.db.User, Drafter: investigating.enricher, Level: investigating.autonomy, Reports: data.db.AIReport, TestTools: cfg.TestTools.List()})
	detection.Engine.SubscribeTransitions(postmortems.OnIncidentTransition)
	log.Info("AIOps Enricher 初始化完成（后台自动分析已启用）")

	return watchingParts{
		conditions: conditions, health: health, capacity: capacitySvc, errorGroups: errorGroups, platformHealth: platformHealth,
		profiles: profileSvc, profileHints: profileHints, postmortems: postmortems,
	}
}

// wireObjectDetectors 自带检测「盘快满了」由容量的预测判，吊销了的机器的盘不再列、不再判；「盘或内存要坏了」由 hosthealth 判；「数据库、缓存出问题」说过什么记在设置表里
func wireObjectDetectors(conditions *alertcond.Service, forecasts *capacity.Service, health *hosthealth.Book, outside *machines.Service, store datahub.Store, settings database.SettingsRepository) {
	forecasts.SetMachines(outside)
	conditions.SetDisks(forecasts)
	health.SetMachines(outside)
	conditions.SetHardware(health)
	conditions.SetMiddleware(middlewaretroubles.NewWatcher(store, store, settings))
}
