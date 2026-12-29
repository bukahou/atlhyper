// Package accountcommand 主控程序的 reset-password 子命令：给一个本地账号发设定码。
//
// 没有发信、管理员之间也不能互相重置密码，所以管理员自己忘了密码时，网页上没有路可走；能在主控的容器里跑命令的人用它。
// 主控正开着时也能用：口令、设定码、登录都在库里，每次请求都从库里看
package accountcommand

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/common/logger"
)

// ResetPassword 子命令的名字
const ResetPassword = "reset-password"

// 退出码（与 backup / restore 的同一套，见 --help）
const (
	exitOK      = 0
	exitFailed  = 1
	exitUsage   = 2
	exitRefused = 3
)

// refusal 条件不满足，什么都没动
type refusal string

func (r refusal) Error() string { return string(r) }

// Run 执行 reset-password（args 不含子命令的名字），返回退出码。码与地址只写到 stdout，⛔ 不进日志
func Run(args []string, stdout, stderr io.Writer) int {
	logger.Init(logger.Config{Level: "warn", Output: stderr})
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(stderr, "用法：%s <账号>（说明见 --help）\n", ResetPassword)
		return exitUsage
	}
	cfg, err := config.LoadAccountRecovery()
	if err != nil {
		fmt.Fprintf(stderr, "配置无效：%v\n要在主控的容器里跑，用主控自己的那几个环境变量\n", err)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	code, err := issue(ctx, cfg, args[0], stderr)
	var refused refusal
	switch {
	case errors.As(err, &refused):
		fmt.Fprintf(stderr, "没有做：%s\n", refused)
		return exitRefused
	case err != nil:
		fmt.Fprintf(stderr, "没有做成：%v\n", err)
		return exitFailed
	}
	fmt.Fprint(stdout, text(code, cfg.PublicURL))
	if left := unfinished(code); left != "" {
		fmt.Fprintf(stderr, "没有做完：%s。码可以用；请再跑一次这个命令，会给一个新的码，上面这个随之作废\n", left)
		return exitFailed
	}
	return exitOK
}

func issue(ctx context.Context, cfg config.AccountRecovery, name string, stderr io.Writer) (*localaccounts.SetupCode, error) {
	db, err := openMasterDatabase(cfg.Database)
	if err != nil {
		return nil, err
	}
	defer db.Conn.Close()
	// 只用来断开：不管主控打没打开 MCP 入口都一样断，所以不用读它的那几项配置
	programs, err := programaccess.NewProgramAccess(programaccess.Config{DB: db.Conn, Users: db.User, RootKey: cfg.Encryption.Key})
	if err != nil {
		return nil, err
	}
	accounts, err := localaccounts.NewLocalAccounts(localaccounts.Config{
		DB: db.Conn, Users: db.LocalAccount, Sessions: session.NewSessionManager(session.Config{}, db.AuthSessions),
		Roster:  membership.NewMembership(db.Members),
		RootKey: cfg.Encryption.Key, PreviousRootKeys: cfg.Encryption.PreviousKeys, PublicURL: cfg.PublicURL,
		CredentialsReplaced: programs.DisconnectAll,
	})
	if err != nil {
		return nil, err
	}
	user, err := accounts.FindByLoginName(ctx, name)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, refusal(fmt.Sprintf("没有 %q 这个本地账号（用外部账号登录的人没有密码，服务账号也没有）", name))
	}
	code, err := accounts.IssueSetupCode(ctx, 0, user.ID, true)
	if errors.Is(err, localaccount.CodeAccountDisabled) {
		return nil, refusal(fmt.Sprintf("%q 这个账号停用了，要先由别的管理员启用", name))
	}
	if err != nil {
		return nil, err
	}
	if err := db.Audit.Create(ctx, auditRecord(user)); err != nil {
		fmt.Fprintf(stderr, "码已经发出来了，但审计没记上：%v\n", err)
	}
	return code, nil
}

// openMasterDatabase 主控的库：要已经在、表结构就是这一版的。⛔ 不建库、不升级 —— 那是主控启动时做的事
func openMasterDatabase(cfg config.DatabaseConfig) (*database.DB, error) {
	path, _ := config.ResolveDBPath(cfg.Path)
	if _, err := os.Stat(path); err != nil {
		return nil, refusal(fmt.Sprintf("%s 没有主控的库（由 MASTER_DB_PATH 决定）", path))
	}
	conn, err := database.OpenSQLiteFile(path)
	if err != nil {
		return nil, err
	}
	dialect := sqlite.NewDialect()
	version, err := dialect.SchemaVersion(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	want, err := sqlite.CodeSchemaVersion()
	if err != nil || version != want {
		conn.Close()
		return nil, errors.Join(err, refusal(fmt.Sprintf("库的表结构是第 %d 版，这个程序认得的是第 %d 版：用正在跑的那个主控自己的程序（在它的容器里跑）", version, want)))
	}
	db := &database.DB{Conn: conn, SchemaVersion: version}
	repo.Init(db, dialect)
	return db, nil
}

// auditRecord 审计里的一条：在服务器上，给谁发了设定码。没有登录的人，所以「谁」空着，由来源 cli 说明
func auditRecord(user *database.User) *database.AuditLog {
	return &database.AuditLog{
		Timestamp: time.Now(), Source: "cli", Action: "create", Resource: "setup_code", Method: "CLI", Path: ResetPassword,
		StatusCode: 200, Success: true, Target: &database.AuditTarget{Kind: "setup_code", Name: user.Label()},
	}
}

// unfinished 哪一样没做成；都做成了为空
func unfinished(code *localaccounts.SetupCode) string {
	switch {
	case code.SessionsKept:
		return "他以前的网页登录没有退出成，可能还能用"
	case code.ProgramsKept:
		return "他连着的外部程序（经 MCP）可能没断干净"
	}
	return ""
}

func text(code *localaccounts.SetupCode, publicURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s 的旧密码已经作废", code.Username)
	if !code.SessionsKept {
		fmt.Fprintf(&b, "，他的 %d 条登录都退出了", code.EndedSessions)
	}
	b.WriteString("。\n")
	if !code.ProgramsKept {
		b.WriteString("他连着的外部程序（经 MCP）也都断开了。\n")
	}
	b.WriteString("\n")
	if publicURL != "" {
		fmt.Fprintf(&b, "打开这个地址设新密码：\n  %s\n\n", code.Link)
	} else {
		fmt.Fprintf(&b, "在浏览器里打开主控的地址，后面接上：\n  %s\n\n", code.Link)
	}
	fmt.Fprintf(&b, "或者在登录页点「我有设定码」，填：\n  账号    %s\n  设定码  %s\n\n", code.Username, code.Code)
	fmt.Fprintf(&b, "只显示这一次，%s（%s）之前有效，用一次就作废。拿到它的人就能登录成这个账号。\n",
		code.ExpiresAt.Local().Format("2006-01-02 15:04"), code.ExpiresAt.UTC().Format(time.RFC3339))
	return b.String()
}
