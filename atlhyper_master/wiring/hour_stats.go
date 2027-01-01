package wiring

import (
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/hourstats"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// NewHourStats 按整点存下的服务统计，并告诉引擎从哪里取
func NewHourStats(db *database.DB, cmds *operations.CommandService, store datahub.Store, engine aiops.Engine) *hourstats.Service {
	hours := hourstats.NewHourStatsService(db.HourStats, db.DayStats, cmds, store)
	engine.SetServiceHours(hours)
	return hours
}
