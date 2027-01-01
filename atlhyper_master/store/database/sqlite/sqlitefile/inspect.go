package sqlitefile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/pressly/goose/v3"
	goosedb "github.com/pressly/goose/v3/database"
)

// integrityFindings 完整性检查最多列几处
const integrityFindings = 5

// ErrDamaged 库文件坏了，或不是带表结构版本的 SQLite 库
var ErrDamaged = errors.New("库文件损坏")

// ErrUnversioned 库里没有表结构版本（记版本之前的旧库就是这样）；与 ErrDamaged 一起返回
var ErrUnversioned = errors.New("读不出表结构版本")

// OpenStandalone 打开一份单文件的副本：只读，不加锁、不在旁边建文件，只读的目录里也能用；⛔ 不能用在有别的进程在写的库上
func OpenStandalone(path string) (*sql.DB, error) {
	return sql.Open("sqlite", fileURI(path, url.Values{"mode": {"ro"}, "immutable": {"1"}}))
}

// InspectStandalone 核对一份单文件的副本（怎么打开见 OpenStandalone）：完整性检查，并读出表结构版本（goose 记的最新迁移编号）。
// 坏了时返回的错误 errors.Is 认 ErrDamaged
func InspectStandalone(ctx context.Context, path string) (schemaVersion int64, err error) {
	pool, err := OpenStandalone(path)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, pool.Close()) }()

	if err := checkIntegrity(ctx, pool); err != nil {
		return 0, damagedIfCorrupt(err)
	}
	store, err := goosedb.NewStore(goosedb.DialectSQLite3, goose.DefaultTablename)
	if err != nil {
		return 0, err
	}
	version, err := store.GetLatestVersion(ctx, pool)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return 0, ctxErr
		}
		return 0, fmt.Errorf("%w：%w: %w", ErrDamaged, ErrUnversioned, err)
	}
	return version, nil
}

func checkIntegrity(ctx context.Context, pool *sql.DB) error {
	rows, err := pool.QueryContext(ctx, fmt.Sprintf(`PRAGMA integrity_check(%d)`, integrityFindings))
	if err != nil {
		return err
	}
	defer rows.Close()
	var findings []string
	for rows.Next() {
		var finding string
		if err := rows.Scan(&finding); err != nil {
			return err
		}
		findings = append(findings, finding)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(findings) == 1 && findings[0] == "ok" { // SQLite 约定：没有问题时只返回一行 ok
		return nil
	}
	return fmt.Errorf("%w：%s", ErrDamaged, strings.Join(findings, "；"))
}

func damagedIfCorrupt(err error) error {
	if isDamaged(err) && !errors.Is(err, ErrDamaged) {
		return fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	return err
}

// LiveSchemaVersion 正在用的库（可以有别的进程开着）的表结构版本；没有记版本的旧库是 0。
// 一张表都没有（刚建的空库）时 empty 为 true
func LiveSchemaVersion(ctx context.Context, path string) (version int64, empty bool, err error) {
	s, err := openSession(ctx, path, "query_only(1)")
	if err != nil {
		return 0, false, damagedIfCorrupt(err)
	}
	defer func() { err = errors.Join(err, s.close()) }()
	var tables, versioned int
	if err := s.conn.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE name = ?) FROM sqlite_schema WHERE type = 'table'`, goose.DefaultTablename).
		Scan(&tables, &versioned); err != nil {
		return 0, false, damagedIfCorrupt(fmt.Errorf("读 %s 的表: %w", path, err))
	}
	if versioned == 0 {
		return 0, tables == 0, nil
	}
	store, err := goosedb.NewStore(goosedb.DialectSQLite3, goose.DefaultTablename)
	if err != nil {
		return 0, false, err
	}
	if version, err = store.GetLatestVersion(ctx, s.conn); err != nil {
		return 0, false, damagedIfCorrupt(fmt.Errorf("读 %s 的表结构版本: %w", path, err))
	}
	return version, false, nil
}
