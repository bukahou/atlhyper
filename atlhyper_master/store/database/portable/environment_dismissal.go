package portable

type EnvironmentDismissalDialect struct{}

func (d *EnvironmentDismissalDialect) SelectItems(userID int64, clusterID string) (string, []any) {
	return `SELECT item FROM environment_dismissals WHERE user_id = ? AND cluster_id = ? ORDER BY item`, []any{userID, clusterID}
}
