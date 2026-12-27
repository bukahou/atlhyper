package atlhyper_master_v2

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/writinglang"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/clockdiff"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/detector"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/nodeagents"
	"AtlHyper/atlhyper_master_v2/notifier"
	"AtlHyper/atlhyper_master_v2/notifier/source"
	"AtlHyper/atlhyper_master_v2/telemetrygap"
	"AtlHyper/atlhyper_master_v2/whileblind"
	"AtlHyper/atlhyper_master_v2/wording"
)

// newNodeAgents 各台节点上的 Agent 断没断：每份快照判一次，通知模块读
func newNodeAgents() *nodeagents.Memory { return nodeagents.NewMemory() }

// missedTroubles 监控数据断着的那一段里坏过又好了的，数据回来之后经 Station 回头看
func missedTroubles(apm apmwindow.Querier, hours aiops.ServiceHourReader) source.MissedReader {
	return whileblind.NewReader(apm, hours)
}

// notifierConfig 通知模块的配置：告警来源读哪里、自带检测里只发告警的几项开没开
func notifierConfig(cfg *config.AppConfig, db *database.DB, engine aiops.Engine, store datahub.Store, detectors *detector.SwitchService, telemetry *telemetrygap.Memory, clocks *clockdiff.Memory, nodeAgents *nodeagents.Memory, missed source.MissedReader, location *time.Location, language *writinglang.Settings) notifier.Config {
	traces, _ := engine.(source.TraceShareReader)
	return notifier.Config{
		Repos:                  notifyPipelineRepos(db, engine),
		SMTP:                   db.NotifySMTP,
		Events:                 db.Event,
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
		K8sEventCheckInterval:  cfg.EventAlert.CheckInterval,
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
