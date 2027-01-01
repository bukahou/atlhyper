package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type codeRegistrationDialect struct{}

func (d *Dialect) CodeRegistration() database.CodeRegistrationDialect {
	return &codeRegistrationDialect{}
}

const codeRegistrationCols = `namespace, service, environment, repo, subdir, created_at, updated_at`

func (d *codeRegistrationDialect) SelectAll() (string, []any) {
	return `SELECT ` + codeRegistrationCols + ` FROM code_registrations ORDER BY namespace, service, environment IS NOT NULL, environment`, nil
}

// Upsert 冲突键与唯一索引一致（NULL 与空串是两种登记）
func (d *codeRegistrationDialect) Upsert(r database.CodeRegistration) (string, []any) {
	return `INSERT INTO code_registrations (` + codeRegistrationCols + `) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(namespace, service, environment IS NULL, ifnull(environment, '')) DO UPDATE SET
			repo = excluded.repo, subdir = excluded.subdir, updated_at = excluded.updated_at`,
		[]any{r.Namespace, r.Service, nullableEnv(r.Env), r.Repo, r.Subdir, portable.UTCStamp(r.CreatedAt), portable.UTCStamp(r.UpdatedAt)}
}

func (d *codeRegistrationDialect) Delete(namespace, service string, env *string) (string, []any) {
	if env == nil {
		return `DELETE FROM code_registrations WHERE namespace = ? AND service = ? AND environment IS NULL`, []any{namespace, service}
	}
	return `DELETE FROM code_registrations WHERE namespace = ? AND service = ? AND environment = ?`, []any{namespace, service, *env}
}

func (d *codeRegistrationDialect) ScanRow(row interface{ Scan(...any) error }) (database.CodeRegistration, error) {
	var r database.CodeRegistration
	var env sql.NullString
	var created, updated string
	if err := row.Scan(&r.Namespace, &r.Service, &env, &r.Repo, &r.Subdir, &created, &updated); err != nil {
		return r, err
	}
	r.Env = envOf(env)
	var err error
	if r.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
		return r, fmt.Errorf("登记的 created_at %q: %w", created, err)
	}
	if r.UpdatedAt, err = time.Parse(time.RFC3339, updated); err != nil {
		return r, fmt.Errorf("登记的 updated_at %q: %w", updated, err)
	}
	return r, nil
}

var _ database.CodeRegistrationDialect = (*codeRegistrationDialect)(nil)
