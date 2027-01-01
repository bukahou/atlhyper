package atlhyper_master

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/datagap/whileblind"
	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/notify/source"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/writinglang"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
)

// newNodeAgents 各台节点上的 Agent 断没断：每份快照判一次，通知模块读
func newNodeAgents() *nodeagents.Memory { return nodeagents.NewMemory() }

// missedTroubles 监控数据断着的那一段里坏过又好了的，数据回来之后经 Station 回头看
func missedTroubles(apm apmwindow.Querier, hours aiops.ServiceHourReader) source.MissedReader {
	return whileblind.NewReader(apm, hours)
}

// notifierConfig 通知模块的配置：告警来源读哪里、自带检测里只发告警的几项开没开
func notifierConfig(cfg *config.AppConfig, db *database.DB, engine aiops.Engine, store datahub.Store, detectors *detectorswitch.SwitchService, telemetry *telemetrygap.Memory, clocks *clockdiff.Memory, nodeAgents *nodeagents.Memory, missed source.MissedReader, location *time.Location, language *writinglang.Settings) notify.Config {
	traces, _ := engine.(source.TraceShareReader)
	return notify.Config{
		Repos:                  wiring.NotifyPipelineRepos(db, engine),
		SMTP:                   db.NotifySMTP,
		Agents:                 store,
		PublicURL:              cfg.Server.PublicURL,
		Location:               location,
		Language:               func() wording.Language { return backgroundLanguage(language) },
		HeartbeatCheckInterval: cfg.DataHub.HeartbeatExpire / 2,
		HeartbeatOfflineAfter:  cfg.DataHub.HeartbeatExpire,
		HeartbeatEnabled:       func() bool { return detectors.Enabled(model.DetectorAgentOffline) },
		Telemetry:              telemetry,
		Missed:                 missed,
		Clocks:                 clocks,
		TraceShare:             traces,
		TelemetryGapEnabled:    func() bool { return detectors.Enabled(model.DetectorTelemetryGap) },
		NodeAgents:             nodeAgents,
		NodeAgentEnabled:       func() bool { return detectors.Enabled(model.DetectorNodeAgentGone) },
		PlanWaitingEnabled:     func() bool { return detectors.Enabled(model.DetectorPlanWaiting) },
	}
}

// writingLanguageTimeout 读后台写作语言的时限：通知在管道的协程里写，等不起
const writingLanguageTimeout = 5 * time.Second

// backgroundLanguage 此刻的后台写作语言；读不到按默认语言
func backgroundLanguage(settings *writinglang.Settings) wording.Language {
	ctx, cancel := context.WithTimeout(context.Background(), writingLanguageTimeout)
	defer cancel()
	return settings.Language(ctx)
}

// newNotifier 通知模块，并订阅引擎与方案的变化。订阅排在调查、剖析建议、复盘之后
func newNotifier(cfg *config.AppConfig, opsLocation *time.Location, modules moduleParts) (*notify.Manager, error) {
	// 初始化通知模块：告警来源（事件变化、Agent 心跳、K8s 事件）→ 管道 → 发送
	alertMgr, err := notify.NewAlertManager(notifierConfig(cfg, modules.db, modules.engine, modules.store, modules.detectors, modules.telemetryGaps, modules.clocks, modules.nodeAgents, missedTroubles(modules.queries, modules.hourStats), opsLocation, modules.writingLanguage))
	if err != nil {
		return nil, fmt.Errorf("failed to init alert manager: %w", err)
	}
	// 事件变化交给通知模块。回调只入队：引擎拿着事件写入队列的锁时调用它
	modules.enricher.SetNotifyPolicy(alertMgr) // 起草复盘时这起事件适用的通知策略（从通知的实际配置渲染）
	modules.engine.SubscribeTransitions(alertMgr.OnIncidentTransition)
	modules.engine.SubscribeLinks(alertMgr.OnIncidentLink)
	modules.engine.SubscribeImpacts(alertMgr.OnIncidentImpacts) // 被连带的对象写进源头那条的影响范围
	modules.engine.SubscribeCoGroups(alertMgr.OnIncidentCoGroup)
	// 方案在等人批准、有了结果、3 档自己执行时发一条说明（跟着事件告警的路由）
	modules.planner.SubscribeActivity(alertMgr.OnIncidentActivity)
	log.Info("通知模块初始化完成")

	return alertMgr, nil
}
