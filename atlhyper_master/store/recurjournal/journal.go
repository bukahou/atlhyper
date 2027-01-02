// Package recurjournal 主库是 SQLite 时的复发日志：主库旁边另一个 SQLite 文件（database.RecurrenceJournal 的实现）。
//
// 单独一个文件是为了单独一把写锁：SQLite 一个库文件只有一把写锁，主库的写锁被别的事务一直占着时，
// 同一个库里的任何写都会一起等；日志库照样写得进。与主库放在同一个目录（同一个卷）：不加挂载，备份与清理跟主库在一处
package recurjournal

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"path/filepath"
	"time"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/schemaguard"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/recurjournal/schema"
	"AtlHyper/common/logger"
)

var log = logger.Module("Database.RecurJournal")

// FileName 复发日志库的文件名（放在主库所在的目录）
const FileName = "incident-journal.db"

// PathBeside 主库 mainDBPath 旁边的复发日志库路径
func PathBeside(mainDBPath string) string {
	return filepath.Join(filepath.Dir(mainDBPath), FileName)
}

// CodeSchemaVersion 这版代码认得的复发日志库最新表结构版本
func CodeSchemaVersion() (int64, error) {
	return schemaguard.NewestMigration(schema.FS)
}

// Journal 复发日志库
type Journal struct {
	conn *sql.DB
}

var _ database.RecurrenceJournal = (*Journal)(nil)

// OpenRecurrenceJournal 打开（没有就建）path 处的复发日志库并执行它自己的表结构迁移
func OpenRecurrenceJournal(path string) (*Journal, error) {
	conn, err := sqliteconn.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("打开复发日志库: %w", err)
	}
	if err := sqliteconn.CheckWritable(context.Background(), conn, path); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("复发日志库: %w", err)
	}
	if err := migrateJournal(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Journal{conn: conn}, nil
}

// migrateJournal 按版本执行日志库的表结构迁移（schema/*.sql，goose；版本表在日志库自己的文件里）
func migrateJournal(conn *sql.DB) error {
	ctx := context.Background()
	provider, err := goose.NewProvider(goose.DialectSQLite3, conn, schema.FS, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return fmt.Errorf("加载复发日志库的表结构迁移: %w", err)
	}
	if err := schemaguard.RefuseNewerThanCode(ctx, provider, "复发日志库"); err != nil {
		return err
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("执行复发日志库的表结构迁移: %w", err)
	}
	for _, r := range results {
		log.Info("已执行复发日志库的表结构迁移", "version", r.Source.Version, "file", path.Base(r.Source.Path))
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("读复发日志库的表结构版本: %w", err)
	}
	log.Info("复发日志库已就绪", "schemaVersion", version)
	return nil
}

// RecordPending 见 database.RecurrenceJournal
func (j *Journal) RecordPending(ctx context.Context, p database.PendingRecurrence) error {
	_, err := j.conn.ExecContext(ctx, `INSERT OR IGNORE INTO pending_recurrences
		(incident_id, recurred_at, state, event_type, entity_key, detail, journaled_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.IncidentID, database.Stamp(p.RecurredAt), p.State, p.EventType, p.EntityKey, p.Detail, database.Stamp(p.JournaledAt))
	return err
}

// ClearPending 见 database.RecurrenceJournal
func (j *Journal) ClearPending(ctx context.Context, incidentID string, recurredAt time.Time) error {
	_, err := j.conn.ExecContext(ctx, `DELETE FROM pending_recurrences WHERE incident_id = ? AND recurred_at = ?`,
		incidentID, database.Stamp(recurredAt))
	return err
}

// ListPending 见 database.RecurrenceJournal
func (j *Journal) ListPending(ctx context.Context) ([]database.PendingRecurrence, error) {
	rows, err := j.conn.QueryContext(ctx, `SELECT incident_id, recurred_at, state, event_type, entity_key, detail, journaled_at
		FROM pending_recurrences ORDER BY journaled_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []database.PendingRecurrence
	for rows.Next() {
		var p database.PendingRecurrence
		var recurredAt, journaledAt string
		if err := rows.Scan(&p.IncidentID, &recurredAt, &p.State, &p.EventType, &p.EntityKey, &p.Detail, &journaledAt); err != nil {
			return nil, err
		}
		if p.RecurredAt, err = time.Parse(time.RFC3339, recurredAt); err != nil {
			return nil, fmt.Errorf("复发日志里事件 %s 的复发时刻读不出: %w", p.IncidentID, err)
		}
		if p.JournaledAt, err = time.Parse(time.RFC3339, journaledAt); err != nil {
			return nil, fmt.Errorf("复发日志里事件 %s 的记下时刻读不出: %w", p.IncidentID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Close 见 database.RecurrenceJournal
func (j *Journal) Close() error {
	return j.conn.Close()
}
