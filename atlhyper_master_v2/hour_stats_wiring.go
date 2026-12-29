package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/hourstats"
	"AtlHyper/atlhyper_master_v2/service/operations"
)

// newHourStats 按整点存下的服务统计，并告诉引擎从哪里取
func newHourStats(db *database.DB, cmds *operations.CommandService, store datahub.Store, engine aiops.Engine) *hourstats.Service {
	hours := hourstats.NewHourStatsService(db.HourStats, cmds, store)
	engine.SetServiceHours(hours)
	return hours
}
