// atlhyper_master_v2/database/repo/user_identity.go
// UserIdentityRepository 实现
package repo

import (
	"context"
	"database/sql"
	"errors"

	"AtlHyper/atlhyper_master/store/database"
)

type userIdentityRepo struct {
	db      *sql.DB
	dialect database.UserIdentityDialect
}

func newUserIdentityRepo(db *sql.DB, dialect database.UserIdentityDialect) *userIdentityRepo {
	return &userIdentityRepo{db: db, dialect: dialect}
}

func (r *userIdentityRepo) FindUserID(ctx context.Context, issuer, subject string) (int64, bool, error) {
	query, args := r.dialect.SelectUserID(issuer, subject)
	var id int64
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

var _ database.UserIdentityRepository = (*userIdentityRepo)(nil)
