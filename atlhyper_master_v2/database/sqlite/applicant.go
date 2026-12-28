// atlhyper_master_v2/database/sqlite/applicant.go
// SQLite ApplicantDialect 实现：users 表里还没批准的那几行（status = 等批准、没通过；只有第三方账号会有），与 preapproved_emails
//
// 每条写都带着状态的条件：拿成员的 id 调用等同于不存在。
package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"AtlHyper/atlhyper_master_v2/database"
)

type applicantDialect struct{}

// Applicant 方言没有状态
func (d *Dialect) Applicant() database.ApplicantDialect { return applicantDialect{} }

const (
	applicantColumns   = `upstream_email_verified, last_attempt_at, ` + userColumns
	preapprovedColumns = `email, role, added_by_id, added_by, created_at`
	// isApplicant 后面接一个状态
	isApplicant = `kind = '` + database.UserKindSocial + `' AND status = ?`
)

func (applicantDialect) SelectApplicants() (string, []any) {
	return fmt.Sprintf(`SELECT `+applicantColumns+` FROM users WHERE kind = '%s' AND status IN (%d, %d) ORDER BY created_at, id`,
		database.UserKindSocial, database.UserStatusWaiting, database.UserStatusRejected), nil
}

func (applicantDialect) SelectWaitingBefore(before time.Time) (string, []any) {
	return `SELECT ` + applicantColumns + ` FROM users WHERE ` + isApplicant + ` AND created_at < ? ORDER BY id`,
		[]any{database.UserStatusWaiting, utcStamp(before)}
}

func (applicantDialect) ScanApplicant(row interface{ Scan(...any) error }) (*database.Applicant, error) {
	a := &database.Applicant{}
	var lastAttempt sql.NullString
	user, err := scanUser(row, &a.EmailVerified, &lastAttempt)
	if err != nil {
		return nil, err
	}
	a.User, a.LastAttemptAt = *user, user.CreatedAt
	if at := parseNullableStamp(lastAttempt); at != nil {
		a.LastAttemptAt = *at
	}
	return a, nil
}

func (applicantDialect) Admit(id int64, from, role int, now time.Time) (string, []any) {
	return `UPDATE users SET status = ?, role = ?, updated_at = ? WHERE id = ? AND ` + isApplicant,
		[]any{database.UserStatusActive, role, utcStamp(now), id, from}
}

func (applicantDialect) SetRejected(id int64, now time.Time) (string, []any) {
	return `UPDATE users SET status = ?, updated_at = ? WHERE id = ? AND ` + isApplicant,
		[]any{database.UserStatusRejected, utcStamp(now), id, database.UserStatusWaiting}
}

func (applicantDialect) RecordAttempt(id int64, now time.Time) (string, []any) {
	return `UPDATE users SET last_attempt_at = ? WHERE id = ? AND kind = ? AND status IN (?, ?)`,
		[]any{utcStamp(now), id, database.UserKindSocial, database.UserStatusWaiting, database.UserStatusRejected}
}

func (applicantDialect) DeleteIdentities(id int64, status int) (string, []any) {
	return `DELETE FROM user_identities WHERE user_id IN (SELECT id FROM users WHERE id = ? AND ` + isApplicant + `)`, []any{id, status}
}

func (applicantDialect) DeleteApplicant(id int64, status int) (string, []any) {
	return `DELETE FROM users WHERE id = ? AND ` + isApplicant, []any{id, status}
}

func (applicantDialect) SelectPreapproved() (string, []any) {
	return `SELECT ` + preapprovedColumns + ` FROM preapproved_emails ORDER BY created_at, email`, nil
}

func (applicantDialect) InsertPreapproved(p *database.PreapprovedEmail, now time.Time) (string, []any) {
	return `INSERT INTO preapproved_emails (` + preapprovedColumns + `) VALUES (?, ?, ?, ?, ?)`,
		[]any{p.Email, p.Role, p.AddedByID, p.AddedBy, utcStamp(now)}
}

func (applicantDialect) TakePreapproved(email string) (string, []any) {
	return `DELETE FROM preapproved_emails WHERE email = ? RETURNING ` + preapprovedColumns, []any{email}
}

func (applicantDialect) ScanPreapproved(row interface{ Scan(...any) error }) (*database.PreapprovedEmail, error) {
	p := &database.PreapprovedEmail{}
	var createdAt string
	if err := row.Scan(&p.Email, &p.Role, &p.AddedByID, &p.AddedBy, &createdAt); err != nil {
		return nil, err
	}
	p.CreatedAt = parseStamp(createdAt)
	return p, nil
}

func (applicantDialect) IsDuplicateEmail(err error) bool {
	return violatesConstraint(err, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}

var _ database.ApplicantDialect = applicantDialect{}
