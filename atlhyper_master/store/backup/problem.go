package backup

import (
	"context"
	"errors"
	"io/fs"
	"syscall"

	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
)

// Code 没做成的原因。脚本按它判断（--json 的 error.code），只加不改
type Code string

const (
	CodeTargetExists    Code = "target_exists"      // 目标已经有了，不覆盖
	CodeNoSpace         Code = "no_space"           // 动手之前算出来放不下
	CodeDatabaseMissing Code = "database_missing"   // 配置的路径上没有主库
	CodeDatabaseInUse   Code = "database_in_use"    // 有别的进程开着库（主控没停）
	CodeRestoreRunning  Code = "restore_running"    // 另一个还原正在做
	CodeBackupNewer     Code = "backup_newer"       // 备份比这版程序新
	CodeOwnerMismatch   Code = "owner_mismatch"     // 库属于别的用户，还原后主控会读不了
	CodeUnsupported     Code = "unsupported"        // 这个平台上判断不了主控开没开着
	CodeBackupInvalid   Code = "backup_invalid"     // 备份缺文件、对不上校验和，或库文件坏了
	CodeDatabaseDamaged Code = "database_damaged"   // 要备份的库本身坏了
	CodeDiskFull        Code = "disk_full"          // 写到一半满了
	CodeNotWritable     Code = "not_writable"       // 没有权限写，或文件系统是只读的
	CodeInterrupted     Code = "interrupted"        // 被停掉
	CodeRestoreHalfDone Code = "restore_unfinished" // 换库换到一半失败，又没能退回去
	CodeFailed          Code = "failed"             // 其他
)

// DataState 还原没做成时，数据目录现在是什么样
type DataState string

const (
	DataUnchanged  DataState = "unchanged"  // 和还原之前一样
	DataUnfinished DataState = "unfinished" // 换到一半；主控会拒绝启动，重新还原一次就好
	DataRestored   DataState = "restored"   // 已经换好并核对过，只是最后一步收尾没做成
)

// Problem 没做成：原因的代码、给人看的说明
type Problem struct {
	Code    Code
	Message string
	// Data 只有还原才填
	Data DataState
	Err  error
}

func (p *Problem) Error() string {
	if p.Err == nil {
		return p.Message
	}
	return p.Message + "：" + p.Err.Error()
}

func (p *Problem) Unwrap() error { return p.Err }

// refuse 条件不满足，什么都没动
func refuse(code Code, message string) *Problem {
	return &Problem{Code: code, Message: message}
}

// failure 做某件事时出错，按错误的种类归到代码；已经归过的原样返回
func failure(doing string, err error) *Problem {
	var known *Problem
	if errors.As(err, &known) {
		return known
	}
	code := CodeFailed
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return &Problem{Code: CodeInterrupted, Message: doing + "时被停掉了"}
	case errors.Is(err, sqlitefile.ErrDamaged):
		return &Problem{Code: CodeDatabaseDamaged, Err: err,
			Message: "主控的库有损坏，没有留下备份；要保留现状，请停掉主控后把整个数据目录原样拷走"}
	case sqlitefile.IsDiskFull(err):
		code = CodeDiskFull
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		code = CodeNotWritable
	}
	return &Problem{Code: code, Message: doing + "没成", Err: err}
}
