package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master/detect/aiops/expected"
	"AtlHyper/atlhyper_master/notify/notifier/pipeline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// interruptionSources 计划内的中断从哪几种来源认：人设的维护时段（盖住的范围更大，先问）；策略只能停旧起新的发布
// （起止读快照与变更记录）
func interruptionSources(db *database.DB, snaps expected.Snapshots, rollouts expected.Rollouts) expected.Judges {
	return expected.Judges{expected.NewWindowJudge(db.MaintenanceWindows), expected.NewRolloutJudge(snaps, rollouts)}
}

// notifyPipelineRepos 通知管道读写的仓库
func notifyPipelineRepos(db *database.DB, engine aiops.Engine) pipeline.Repos {
	return pipeline.Repos{
		Policy: db.NotifyPolicy, Alerts: db.NotifyAlert, Deliveries: db.NotifyDelivery,
		Receivers: db.NotifyReceiver, Rules: db.NotifyRule, Silences: db.NotifySilence, Notices: db.NotifyNotice,
		Windows:   db.MaintenanceWindows,
		Incidents: db.AIOpsIncident, Clearing: engine, Memory: engine, Plans: db.ActionPlans,
	}
}
