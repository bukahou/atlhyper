package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type codeRegistrationDialect struct {
	portable.CodeRegistrationDialect
}

func (d *Dialect) CodeRegistration() database.CodeRegistrationDialect {
	return &codeRegistrationDialect{}
}

// Upsert 冲突键与唯一索引一致（NULL 与空串是两种登记）
func (d *codeRegistrationDialect) Upsert(r database.CodeRegistration) (string, []any) {
	return `INSERT INTO code_registrations (` + portable.CodeRegistrationCols + `) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			repo = VALUES(repo), subdir = VALUES(subdir), updated_at = VALUES(updated_at)`,
		[]any{r.Namespace, r.Service, portable.NullableEnv(r.Env), r.Repo, r.Subdir, portable.UTCStamp(r.CreatedAt), portable.UTCStamp(r.UpdatedAt)}
}

var _ database.CodeRegistrationDialect = (*codeRegistrationDialect)(nil)
