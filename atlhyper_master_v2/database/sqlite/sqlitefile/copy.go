package sqlitefile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"modernc.org/sqlite"
)

// copyStepPages 每复制这么多页看一次要不要停（默认页大小 4 KiB 时是 1 MiB）
const copyStepPages = 256

// lockWait 等别的进程放开写锁的上限（毫秒；与主控连接的忙等超时相同）
const lockWait = "busy_timeout(5000)"

// CopyPlan 一个库文件复制到哪。路径都是绝对路径；Target 不能已经存在
type CopyPlan struct {
	Source string
	Target string
}

// CopyAtSameInstant 把 main 与 beside 里的库各复制一份，副本是同一时刻的内容；源库可以正被别的进程读写。
//
// SQLite 没有跨文件的快照，「同一时刻」这样得到：先占住 beside 各库的写锁（这时谁也改不了它们），
// 打开 main 的读快照，再打开 beside 各库的读快照，然后放开写锁。放开之前 beside 没有变过，
// 所以这几个快照都是 main 的快照打开那一刻的内容。占锁只有打开快照的工夫，复制在放开之后做；
// main 的写锁不占。复制期间源库照常读写，只是 -wal 要等复制完才能从头用起。
//
// 每份副本是单独一个文件（不带 -wal、-shm），权限 0600。返回那一刻的时间；出错时可能留下没写完的副本，由调用方清理。
// 源库坏了时 errors.Is 认 ErrDamaged
func CopyAtSameInstant(ctx context.Context, main CopyPlan, beside ...CopyPlan) (time.Time, error) {
	return copier{now: time.Now}.copy(ctx, main, beside)
}

type copier struct {
	now func() time.Time
	// afterMainSnapshot 在 main 与 beside 的快照之间调用（测试用；nil = 不调）
	afterMainSnapshot func()
}

func (c copier) copy(ctx context.Context, main CopyPlan, beside []CopyPlan) (takenAt time.Time, err error) {
	plans := append([]CopyPlan{main}, beside...)
	readers := make([]*session, 0, len(plans))
	gates := make([]*session, 0, len(beside))
	defer func() {
		for _, s := range append(gates, readers...) {
			err = errors.Join(err, s.close())
		}
		err = damagedIfCorrupt(err)
	}()

	// 连接都先开好（读出表结构），占着写锁的那一段只剩开快照
	for _, plan := range plans {
		reader, err := openSession(ctx, plan.Source, "query_only(1)")
		if err != nil {
			return time.Time{}, err
		}
		readers = append(readers, reader)
	}
	for _, plan := range beside {
		gate, err := openSession(ctx, plan.Source)
		if err != nil {
			return time.Time{}, err
		}
		gates = append(gates, gate)
	}

	for _, gate := range gates {
		if err := gate.exec(ctx, `BEGIN IMMEDIATE`); err != nil {
			return time.Time{}, fmt.Errorf("占 %s 的写锁: %w", gate.path, err)
		}
	}
	takenAt = c.now()
	for i, reader := range readers {
		if err := reader.beginSnapshot(ctx); err != nil {
			return time.Time{}, err
		}
		if i == 0 && c.afterMainSnapshot != nil {
			c.afterMainSnapshot()
		}
	}
	for _, gate := range gates {
		if err := gate.exec(ctx, `ROLLBACK`); err != nil {
			return time.Time{}, fmt.Errorf("放开 %s 的写锁: %w", gate.path, err)
		}
	}

	for i, plan := range plans {
		if err := readers[i].copyPagesTo(ctx, plan.Target); err != nil {
			return time.Time{}, fmt.Errorf("复制 %s: %w", plan.Source, err)
		}
	}
	return takenAt, nil
}

// SizeBytes 这个库现在有多大（按页数算，含还在 -wal 里的）
func SizeBytes(ctx context.Context, path string) (size int64, err error) {
	s, err := openSession(ctx, path, "query_only(1)")
	if err != nil {
		return 0, damagedIfCorrupt(err)
	}
	defer func() { err = errors.Join(err, s.close()) }()
	var pages, pageSize int64
	if err := s.conn.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages); err != nil {
		return 0, fmt.Errorf("读 %s 的页数: %w", path, err)
	}
	if err := s.conn.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		return 0, fmt.Errorf("读 %s 的页大小: %w", path, err)
	}
	return pages * pageSize, nil
}

// session 一条固定的连接：事务要在同一条连接上开始和结束
type session struct {
	path string
	pool *sql.DB
	conn *sql.Conn
}

// openSession 打开已有的库（没有时报错，不新建），读一次表结构
func openSession(ctx context.Context, path string, pragmas ...string) (*session, error) {
	params := url.Values{"mode": {"rw"}, "_pragma": append([]string{lockWait}, pragmas...)}
	pool, err := sql.Open("sqlite", fileURI(path, params))
	if err != nil {
		return nil, fmt.Errorf("打开 %s: %w", path, err)
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("打开 %s: %w", path, err), pool.Close())
	}
	s := &session{path: path, pool: pool, conn: conn}
	if err := s.readSchema(ctx); err != nil {
		return nil, errors.Join(err, s.close())
	}
	return s, nil
}

// close 关掉连接；还开着的事务随连接结束
func (s *session) close() error {
	return errors.Join(s.conn.Close(), s.pool.Close())
}

func (s *session) exec(ctx context.Context, statement string) error {
	_, err := s.conn.ExecContext(ctx, statement)
	return err
}

func (s *session) readSchema(ctx context.Context) error {
	var objects int
	if err := s.conn.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema`).Scan(&objects); err != nil {
		return fmt.Errorf("读 %s: %w", s.path, err)
	}
	return nil
}

// beginSnapshot 打开读快照：BEGIN 本身不读库，读第一次时快照才定下来，之后别人写的都看不到
func (s *session) beginSnapshot(ctx context.Context) error {
	if err := s.exec(ctx, `BEGIN`); err != nil {
		return fmt.Errorf("读 %s: %w", s.path, err)
	}
	return s.readSchema(ctx)
}

// copyPagesTo 用 SQLite 的在线备份接口把当前快照逐页复制到 target。
// 不用 VACUUM INTO：它不能在事务里跑，用不了已经打开的快照
func (s *session) copyPagesTo(ctx context.Context, target string) error {
	created, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := created.Close(); err != nil {
		return err
	}
	err = s.conn.Raw(func(driverConn any) error {
		source, ok := driverConn.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return fmt.Errorf("SQLite 驱动的连接 %T 没有在线备份接口", driverConn)
		}
		// 副本写坏了就整份丢掉，不用回滚日志；落盘由调用方统一做
		params := url.Values{"mode": {"rw"}, "_pragma": {"journal_mode(OFF)", "synchronous(OFF)"}}
		backup, err := source.NewBackup(fileURI(target, params))
		if err != nil {
			return err
		}
		return errors.Join(stepUntilDone(ctx, backup), backup.Finish())
	})
	if err != nil {
		return err
	}
	return makeStandalone(ctx, target)
}

func stepUntilDone(ctx context.Context, backup *sqlite.Backup) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		more, err := backup.Step(copyStepPages)
		if err != nil || !more {
			return err
		}
	}
}

// makeStandalone 副本的文件头照抄自源库，写着 WAL 模式；改回单文件模式，之后只读打开（包括在只读的目录里）不用建 -shm
func makeStandalone(ctx context.Context, path string) (err error) {
	pool, err := sql.Open("sqlite", fileURI(path, url.Values{"mode": {"rw"}}))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, pool.Close()) }()
	var mode string
	if err := pool.QueryRowContext(ctx, `PRAGMA journal_mode=DELETE`).Scan(&mode); err != nil {
		return fmt.Errorf("把副本改成单文件模式: %w", err)
	}
	if mode != "delete" {
		return fmt.Errorf("副本没改成单文件模式，还是 %s", mode)
	}
	return nil
}
