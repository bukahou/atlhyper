package atlhyper_master_v2

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/detector"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier"
	"AtlHyper/atlhyper_master_v2/telemetrygap"
)

// notifierConfig 通知模块的配置：告警来源读哪里、自带检测里只发告警的几项开没开
func notifierConfig(cfg *config.AppConfig, db *database.DB, engine aiops.Engine, store datahub.Store, detectors *detector.SwitchService, telemetry *telemetrygap.Memory, location *time.Location) notifier.Config {
	return notifier.Config{
		Repos:                  notifyPipelineRepos(db, engine),
		SMTP:                   db.NotifySMTP,
		Events:                 db.Event,
		Agents:                 store,
		PublicURL:              cfg.Server.PublicURL,
		Location:               location,
		HeartbeatCheckInterval: cfg.DataHub.HeartbeatExpire / 2,
		HeartbeatOfflineAfter:  cfg.DataHub.HeartbeatExpire,
		HeartbeatEnabled:       func() bool { return detectors.Enabled(model.DetectorAgentOffline) },
		Telemetry:              telemetry,
		TelemetryGapEnabled:    func() bool { return detectors.Enabled(model.DetectorTelemetryGap) },
		K8sEventCheckInterval:  cfg.EventAlert.CheckInterval,
	}
}
