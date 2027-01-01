package sqlite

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
		ON CONFLICT(id) DO UPDATE SET installation_id = excluded.installation_id, account_login = excluded.account_login`,
		[]any{inst.InstallationID, inst.AccountLogin, now}
}

var _ database.GitHubInstallDialect = (*gitHubInstallDialect)(nil)
