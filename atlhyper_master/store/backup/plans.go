package backup

import (
	"context"
	"path/filepath"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
)

// unfinishedPlans 备份里有几份方案批准了、还没结束（执行中、观察中、正在改回）。还原之后主控会接着看它们，
// 离期限太久的不自动动手、标待核实，所以要先告诉还原的人。比方案更早的备份没有这张表，算 0
func unfinishedPlans(ctx context.Context, backupDir string) (count int, err error) {
	db, err := sqlitefile.OpenStandalone(filepath.Join(backupDir, backupFileName(RoleMain)))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'action_plans'`).Scan(&tables); err != nil || tables == 0 {
		return 0, err
	}
	args := make([]any, 0, len(model.PlanInFlight))
	for _, status := range model.PlanInFlight {
		args = append(args, status)
	}
	in := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM action_plans WHERE status IN (`+in+`)`, args...).Scan(&count)
	return count, err
}
