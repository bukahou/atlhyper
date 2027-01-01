package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/hourstats"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/service/operations"
)

// newHourStats 按整点存下的服务统计，并告诉引擎从哪里取
func newHourStats(db *database.DB, cmds *operations.CommandService, store datahub.Store, engine aiops.Engine) *hourstats.Service {
	hours := hourstats.NewHourStatsService(db.HourStats, db.DayStats, cmds, store)
	engine.SetServiceHours(hours)
	return hours
}

// hourStatsRetention 存着的统计各留多久
func hourStatsRetention(hours *hourstats.Service) (jobs []retentionJob) {
	for _, r := range hours.Retentions() {
		jobs = append(jobs, retentionJob{name: r.Name, keep: r.Keep, purge: r.Purge})
	}
	return jobs
}
