package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type repoServiceDialect struct{}

func (d *repoServiceDialect) SelectAll() (string, []any) {
	return "SELECT repo, namespace, service, environment FROM github_repo_services ORDER BY repo, namespace, service, environment IS NOT NULL, environment", nil
}

func (d *repoServiceDialect) DeleteByRepo(repo string) (string, []any) {
	return "DELETE FROM github_repo_services WHERE repo = ?", []any{repo}
}

func (d *repoServiceDialect) Insert(s database.RepoService) (string, []any) {
	return "INSERT INTO github_repo_services (repo, namespace, service, environment, created_at) VALUES (?, ?, ?, ?, ?)",
		[]any{s.Repo, s.Namespace, s.Service, nullableEnv(s.Env), utcStamp(time.Now())}
}

func (d *repoServiceDialect) ScanRow(rows *sql.Rows) (database.RepoService, error) {
	var s database.RepoService
	var env sql.NullString
	err := rows.Scan(&s.Repo, &s.Namespace, &s.Service, &env)
	s.Env = envOf(env)
	return s, err
}

var _ database.RepoServiceDialect = (*repoServiceDialect)(nil)
