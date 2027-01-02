package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type gitHubInstallDialect struct{ portable.GitHubInstallDialect }

func (d *gitHubInstallDialect) Upsert(inst *database.GitHubInstallation) (string, []any) {
	now := portable.UTCStamp(time.Now())
	return `INSERT INTO github_installations (id, installation_id, account_login, created_at)
		VALUES (1, ?, ?, ?)
		ON DUPLICATE KEY UPDATE installation_id = VALUES(installation_id), account_login = VALUES(account_login)`,
		[]any{inst.InstallationID, inst.AccountLogin, now}
}

var _ database.GitHubInstallDialect = (*gitHubInstallDialect)(nil)
