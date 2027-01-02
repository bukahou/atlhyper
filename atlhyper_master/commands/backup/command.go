// Package backup 主控程序的 backup / backup verify / restore 子命令：参数、输出与退出码。
// 做法都在 backup 包，这里只负责读参数、把结果写给人（默认）或脚本（--json）看
package backup

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/signal"
	"syscall"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/backup"
	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/engines" // 登记认得的那几种数据库
	"AtlHyper/common/logger"
)

// 退出码（写进 --help，脚本按它判断，只加不改）
const (
	exitOK       = 0
	exitFailed   = 1 // 做的时候出错：写满了、没权限、被停掉等
	exitUsage    = 2 // 参数或配置不对
	exitRefused  = 3 // 条件不满足，什么都没动
	exitBadData  = 4 // 备份（或要备份的库）坏了
	exitHalfDone = 5 // 还原换到一半又没能退回去，要人处理
)

// 子命令的名字（--json 的 command）
const (
	nameBackup  = "backup"
	nameVerify  = "backup verify"
	nameRestore = "restore"
)

// errUsage 参数不对
var errUsage = errors.New("参数不对")

// Run 执行子命令（args 不含程序名），返回退出码。
// 结果写 stdout；出错的说明与日志写 stderr，--json 时出错也写成 stdout 上的一个 JSON
func Run(args []string, stdout, stderr io.Writer) int {
	logger.Init(logger.Config{Level: "warn", Output: stderr})
	name, rest := splitName(args)
	if name == "" {
		fmt.Fprintf(stderr, "不认识的子命令 %q\n\n%s", args[0], helpText)
		return exitUsage
	}
	if name == "help" {
		fmt.Fprint(stdout, helpText)
		return exitOK
	}
	dir, asJSON, err := parseArgs(rest)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, helpText)
		return exitOK
	}
	out := output{name: name, asJSON: asJSON, stdout: stdout, stderr: stderr}
	if err != nil {
		return out.usageError(err)
	}

	// 停止信号：备份删掉写到一半的，还原在动库之前停下；已经开始换库时做完再退
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return execute(ctx, out, dir)
}

func splitName(args []string) (name string, rest []string) {
	switch args[0] {
	case "help", "-h", "-help", "--help":
		return "help", nil
	case nameBackup:
		if len(args) > 1 && args[1] == "verify" {
			return nameVerify, args[2:]
		}
		return nameBackup, args[1:]
	case nameRestore:
		return nameRestore, args[1:]
	}
	return "", nil
}

// parseArgs 恰好一个目录；--json 写在目录前后都行
func parseArgs(args []string) (dir string, asJSON bool, err error) {
	flags := flag.NewFlagSet("", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&asJSON, "json", false, "")
	var dirs []string
	for {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return "", asJSON, err
			}
			return "", asJSON, fmt.Errorf("%w：%w", errUsage, err)
		}
		if flags.NArg() == 0 {
			break
		}
		dirs = append(dirs, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if len(dirs) != 1 || dirs[0] == "" {
		return "", asJSON, fmt.Errorf("%w：要写一个目录，写了 %d 个", errUsage, len(dirs))
	}
	return dirs[0], asJSON, nil
}

func execute(ctx context.Context, out output, dir string) int {
	program, err := backup.CurrentProgram()
	if err != nil {
		return out.failed(err)
	}
	if out.name == nameVerify {
		verified, err := backup.Verify(ctx, dir, program)
		if err != nil {
			return out.failed(err)
		}
		return out.done(verified, verifiedText(verified))
	}

	databasePath, err := configuredDatabasePath()
	if err != nil {
		return out.usageError(err)
	}
	if out.name == nameRestore {
		restored, err := backup.Restore(ctx, backup.RestoreRequest{DatabasePath: databasePath, BackupDir: dir, Program: program})
		if err != nil {
			return out.failed(err)
		}
		return out.done(restored, restoredText(restored))
	}
	taken, err := backup.Take(ctx, backup.TakeRequest{DatabasePath: databasePath, TargetDir: dir, Program: program})
	if err != nil {
		return out.failed(err)
	}
	return out.done(taken, takenText(taken))
}

// configuredDatabasePath 主控实际打开的那个主库（与主控启动时同一套配置与规则）
func configuredDatabasePath() (string, error) {
	cfg, err := config.LoadDatabase()
	if err != nil {
		return "", fmt.Errorf("配置无效: %w", err)
	}
	if engine, err := database.EngineFor(cfg.Type); err != nil || !engine.KeptInLocalFile() {
		return "", fmt.Errorf("MASTER_DB_TYPE 是 %s，备份与还原只支持 sqlite（库是本机的一个文件）：用那个数据库自己的备份与还原", cfg.Type)
	}
	path, _ := config.ResolveDBPath(cfg.Path)
	return path, nil
}
