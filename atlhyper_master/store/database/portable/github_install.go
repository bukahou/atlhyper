package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type GitHubInstallDialect struct{}

func (d *GitHubInstallDialect) Select() (string, []any) {
	return "SELECT id, installation_id, account_login, created_at FROM github_installations WHERE id = 1", nil
}

func (d *GitHubInstallDialect) Delete() (string, []any) {
	return "DELETE FROM github_installations WHERE id = 1", nil
}

func (d *GitHubInstallDialect) ScanRow(rows *sql.Rows) (*database.GitHubInstallation, error) {
	inst := &database.GitHubInstallation{}
	var createdAt string
	err := rows.Scan(&inst.ID, &inst.InstallationID, &inst.AccountLogin, &createdAt)
	if err != nil {
		return nil, err
	}
	inst.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	return inst, nil
}
