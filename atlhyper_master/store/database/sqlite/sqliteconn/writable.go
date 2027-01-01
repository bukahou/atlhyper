package sqliteconn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	sqlitedriver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

// openLog 打开库时的日志，与 store/database 同一个模块名
var openLog = logger.Module("Database")

// notWritableError 写明是哪几个文件、归谁、现在是谁在跑、怎么办
type notWritableError struct {
	path  string
	cause error
}

func (e *notWritableError) Unwrap() []error { return []error{database.ErrNotWritable, e.cause} }

func (e *notWritableError) Error() string {
	dir := filepath.Dir(e.path)
	uid, gid := os.Getuid(), os.Getgid()
	return fmt.Sprintf("%s：%s。主控现在以 %d:%d 运行。先停掉主控，再把 %s 连同里面的文件交给它："+
		"Kubernetes 里给 Pod 设 securityContext.fsGroup: %d；存储不理会 fsGroup 的（hostPath、local-path 等）和 docker 的绑定挂载，到放数据的机器上对那个目录 chown -R %d:%d，再 chmod -R u+rwX（%v）",
		database.ErrNotWritable, blockedText(e.path), uid, gid, dir, gid, uid, gid, e.cause)
}

// blockedText 写不进的是哪几个；看不出来时只写库文件
func blockedText(path string) string {
	if blocked := blockedFiles(path); len(blocked) > 0 {
		return strings.Join(blocked, "、")
	}
	if info, err := os.Stat(path); err == nil {
		return describeFile(path, info)
	}
	return path
}

// blockedFiles 目录、库文件与它旁边的附属文件里写不进的，各写归谁、权限
func blockedFiles(path string) []string {
	var blocked []string
	for _, candidate := range []string{filepath.Dir(path), path, path + "-wal", path + "-shm"} {
		if info, err := os.Stat(candidate); err == nil && !writableByUs(candidate) {
			blocked = append(blocked, describeFile(candidate, info))
		}
	}
	return blocked
}

func describeFile(path string, info fs.FileInfo) string {
	owner := "归谁看不出来"
	if uid, gid, ok := FileOwner(info); ok {
		owner = fmt.Sprintf("归 %d:%d", uid, gid)
	}
	return fmt.Sprintf("%s（%s，权限 %04o）", path, owner, info.Mode().Perm())
}

// explainNotWritable 打开或写失败是因为没有权限时换成写明怎么办的错误；别的错误原样返回
func explainNotWritable(path string, err error) error {
	if err == nil || errors.Is(err, database.ErrNotWritable) {
		return err
	}
	denied := errors.Is(err, fs.ErrPermission)
	var driverErr *sqlitedriver.Error
	if errors.As(err, &driverErr) {
		switch driverErr.Code() & 0xff { // 低 8 位是主结果码
		case sqlite3.SQLITE_READONLY, sqlite3.SQLITE_PERM:
			denied = true
		case sqlite3.SQLITE_CANTOPEN: // 也可能是别的缘故（如路径是个目录），真有写不进的才算
			denied = len(blockedFiles(path)) > 0
		}
	}
	if !denied {
		return err
	}
	if absolute, absErr := filepath.Abs(path); absErr == nil {
		path = absolute
	}
	return &notWritableError{path: path, cause: err}
}

// CheckWritable 在事务里真写一次再退回，写不进时返回 database.ErrNotWritable（写明怎么办）；库里什么都不留下。
// SQLite 遇到写不进的文件会改用只读打开、不报错，读一切正常，之后每一次写才失败，所以打开之后要真写一次才知道。
// 等不到写锁的不算：有人正在写，说明写得进
func CheckWritable(ctx context.Context, db *sql.DB, path string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return explainNotWritable(path, err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		if IsLockTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
			openLog.Warn("启动时试写库没等到写锁，照常启动", "path", path, "err", err)
			return nil
		}
		return explainNotWritable(path, err)
	}
	_, writeErr := conn.ExecContext(ctx, `CREATE TABLE atlhyper_write_check (id INTEGER)`)
	_, rollbackErr := conn.ExecContext(ctx, `ROLLBACK`)
	return explainNotWritable(path, errors.Join(writeErr, rollbackErr))
}
