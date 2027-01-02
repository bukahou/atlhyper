// Package account 主控程序的 reset-password 子命令：给一个人一条设密码的链接。
//
// 平时忘了密码，凭寄到邮箱的验证码自己设。收不到（没配发信、发信坏了、账号没有邮箱）、或唯一的管理员只有外部账号而那边登不上时，
// 网页上没有路可走；能在主控的容器里跑命令的人用它。主控正开着时也能用：口令、设定码、登录都在库里，每次请求都从库里看
package account

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/engines" // 登记认得的那几种数据库
	"AtlHyper/atlhyper_master/store/database/repo"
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

// switchFlag 用外部账号登录的人，改成用密码登录：以后不能再用那一家，所以要明说
const switchFlag = "--switch-to-password"

// request 给谁、许不许把用外部账号登录的改成用密码登录
type request struct {
	name     string
	switchTo bool
}

func parse(args []string) (request, bool) {
	var r request
	for _, arg := range args {
		switch {
		case arg == switchFlag:
			r.switchTo = true
		case strings.HasPrefix(arg, "-") || r.name != "":
			return r, false
		default:
			r.name = arg
		}
	}
	return r, r.name != ""
}

// Run 执行 reset-password（args 不含子命令的名字），返回退出码。链接只写到 stdout，⛔ 不进日志
func Run(args []string, stdout, stderr io.Writer) int {
	logger.Init(logger.Config{Level: "warn", Output: stderr})
	req, ok := parse(args)
	if !ok {
		fmt.Fprintf(stderr, "用法：%s <账号、邮箱或编号> [%s]（说明见 --help）\n", ResetPassword, switchFlag)
		return exitUsage
	}
	cfg, engine, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "配置无效：%v\n要在主控的容器里跑，用主控自己的那几个环境变量\n", err)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	done, err := issue(ctx, cfg, engine, req, stderr)
	var refused refusal
	switch {
	case errors.As(err, &refused):
		fmt.Fprintf(stderr, "没有做：%s\n", refused)
		return exitRefused
	case err != nil:
		fmt.Fprintf(stderr, "没有做成：%v\n", err)
		return exitFailed
	}
	fmt.Fprint(stdout, text(done, cfg.PublicURL))
	if left := unfinished(done.code); left != "" {
		fmt.Fprintf(stderr, "没有做完：%s。链接可以用；请再跑一次这个命令，会给一条新的，上面这条随之作废\n", left)
		return exitFailed
	}
	return exitOK
}

// loadConfig 主控自己的那几个环境变量，与它用的那种数据库（MASTER_DB_TYPE，没配时与主控同一个默认值）
func loadConfig() (config.AccountRecovery, database.Engine, error) {
	cfg, err := config.LoadAccountRecovery()
	if err != nil {
		return cfg, nil, err
	}
	engine, err := database.EngineFor(cfg.Database.Type)
	if err != nil {
		return cfg, nil, fmt.Errorf("MASTER_DB_TYPE: %w", err)
	}
	return cfg, engine, database.Config{Type: cfg.Database.Type, Path: cfg.Database.Path, DSN: cfg.Database.DSN}.Check(engine)
}

// issued 给出去的链接；was 动手之前他是什么样
type issued struct {
	code *localaccounts.SetupCode
	was  *database.User
	// hadPassword 他原来设过密码
	hadPassword bool
}

func issue(ctx context.Context, cfg config.AccountRecovery, engine database.Engine, req request, stderr io.Writer) (*issued, error) {
	db, err := openMasterDatabase(cfg.Database, engine)
	if err != nil {
		return nil, err
	}
	defer db.Conn.Close()
	accounts, err := newAccounts(cfg, db)
	if err != nil {
		return nil, err
	}
	user, err := findPerson(ctx, db, accounts, req.name)
	switch {
	case err != nil:
		return nil, err
	case user == nil:
		return nil, refusal(fmt.Sprintf("成员名单里没有 %q（服务账号没有密码，不算）", req.name))
	case user.Status != database.UserStatusActive:
		return nil, refusal(fmt.Sprintf("%q 这个账号停用了，要先由别的管理员启用", req.name))
	}
	holders, err := db.LocalAccount.PasswordHolders(ctx)
	if err != nil {
		return nil, err
	}
	record := func(entry *database.AuditLog) {
		if err := db.Audit.Create(ctx, entry); err != nil {
			fmt.Fprintf(stderr, "已经做了，但审计没记上：%v\n", err)
		}
	}
	if user.Kind == database.UserKindSocial {
		if err := switchToPassword(ctx, db, req, user); err != nil {
			return nil, err
		}
		record(auditRecord(user, "update", "user"))
	}
	code, err := accounts.IssueSetupCode(ctx, 0, user.ID, true)
	if err != nil {
		if user.Kind == database.UserKindSocial {
			return nil, fmt.Errorf("已经改成用密码登录，链接没给出来，请再跑一次这个命令: %w", err)
		}
		return nil, err
	}
	record(auditRecord(user, "create", "setup_code"))
	return &issued{code: code, was: user, hadPassword: holders[user.ID]}, nil
}

// newAccounts 同主控的装配；不寄信
func newAccounts(cfg config.AccountRecovery, db *database.DB) (*localaccounts.LocalAccounts, error) {
	// 只用来断开：不管主控打没打开 MCP 入口都一样断，所以不用读它的那几项配置
	programs, err := programaccess.NewProgramAccess(programaccess.Config{DB: db.Conn, Dialect: db.Engine.KernelDialects().ProgramAccess, Users: db.User, Waiting: db.MCPRequests, RootKey: cfg.Encryption.Key})
	if err != nil {
		return nil, err
	}
	return localaccounts.NewLocalAccounts(localaccounts.Config{
		DB: db.Conn, Dialect: db.Engine.KernelDialects().LocalAccounts, Users: db.LocalAccount, Sessions: session.NewSessionManager(session.Config{}, db.AuthSessions),
		Roster:  membership.NewMembership(db.Members),
		RootKey: cfg.Encryption.Key, PreviousRootKeys: cfg.Encryption.PreviousKeys, PublicURL: cfg.PublicURL,
		CredentialsReplaced: programs.DisconnectAll,
	})
}

// findPerson 账号名、邮箱、成员页上写的编号（#12）都认：先按登录时的规矩找，再按名单上的邮箱（没拿来登录过的也算），再按账号名找用外部账号登录的。
// 没有返回 (nil, nil)
func findPerson(ctx context.Context, db *database.DB, accounts *localaccounts.LocalAccounts, name string) (*database.User, error) {
	if user, err := accounts.FindByLoginName(ctx, name); err != nil || user != nil {
		return user, err
	}
	if number, found := strings.CutPrefix(name, "#"); found {
		id, _ := strconv.ParseInt(number, 10, 64) // 不是数字的是 0，没有这个人
		return personOf(db.User.GetByID(ctx, id))
	}
	if user, err := db.Members.FindByEmail(ctx, db.Conn, name); err != nil || user != nil {
		return user, err
	}
	return personOf(db.User.GetByUsername(ctx, name))
}

// personOf 服务账号当没有
func personOf(user *database.User, err error) (*database.User, error) {
	if err != nil || user == nil || !user.IsPerson() {
		return nil, err
	}
	return user, nil
}

// switchToPassword 用外部账号登录的改成用密码登录；没有明说就不动
func switchToPassword(ctx context.Context, db *database.DB, req request, user *database.User) error {
	if !req.switchTo {
		back := "在成员页让他重新注册"
		if user.Role == database.UserRoleAdmin {
			back = "由另一个管理员先把他降级，再让他重新注册"
		}
		return refusal(fmt.Sprintf("%q 用 %s 登录，没有密码。要改成用密码登录，加上 %s 再跑一次：他以后不能再用 %s 登录，"+
			"要换回去得%s；等级和记录都留着", req.name, user.Upstream, switchFlag, user.Upstream, back))
	}
	roster := membership.NewMembership(db.Members)
	return roster.InTx(ctx, func(on database.Queryer) error { return roster.SwitchToPassword(ctx, on, user.ID) })
}

// openMasterDatabase 主控的库：要已经在、表结构就是这一版的。⛔ 不建库、不升级 —— 那是主控启动时做的事
func openMasterDatabase(cfg config.DatabaseConfig, engine database.Engine) (*database.DB, error) {
	path := ""
	if engine.KeptInLocalFile() {
		path, _ = config.ResolveDBPath(cfg.Path)
		if _, err := os.Stat(path); err != nil {
			return nil, refusal(fmt.Sprintf("%s 没有主控的库（由 MASTER_DB_PATH 决定）", path))
		}
	}
	conn, err := database.Connect(engine, database.Config{Type: cfg.Type, Path: path, DSN: cfg.DSN})
	if err != nil {
		return nil, err
	}
	dialect := engine.Dialect()
	version, err := dialect.SchemaVersion(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	want, err := engine.CodeSchemaVersion()
	if err != nil || version != want {
		conn.Close()
		return nil, errors.Join(err, refusal(fmt.Sprintf("库的表结构是第 %d 版，这个程序认得的是第 %d 版：用正在跑的那个主控自己的程序（在它的容器里跑）", version, want)))
	}
	db := &database.DB{Conn: conn, Engine: engine, SchemaVersion: version}
	repo.Init(db, dialect)
	return db, nil
}

// auditRecord 审计里的一条：在服务器上，对谁做了什么。没有登录的人，所以「谁」空着，由来源 cli 说明
func auditRecord(user *database.User, action, resource string) *database.AuditLog {
	return &database.AuditLog{
		Timestamp: time.Now(), Source: "cli", Action: action, Resource: resource, Method: "CLI", Path: ResetPassword,
		StatusCode: 200, Success: true, Target: &database.AuditTarget{Kind: resource, Name: user.LabelInside()},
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

func text(done *issued, publicURL string) string {
	var b strings.Builder
	code := done.code
	switch {
	case done.was.Kind == database.UserKindSocial:
		fmt.Fprintf(&b, "%s 已经改成用密码登录，不能再用 %s 登录。\n", code.Username, done.was.Upstream)
	case done.hadPassword:
		fmt.Fprintf(&b, "%s 的旧密码已经作废。\n", code.Username)
	default:
		fmt.Fprintf(&b, "%s 还没有密码。\n", code.Username)
	}
	switch {
	case code.SessionsKept:
	case done.was.Kind == database.UserKindSocial: // 改登录方式时已经退出，不在这个数里
		b.WriteString("他的登录都退出了。\n")
	default:
		fmt.Fprintf(&b, "他的 %d 条登录都退出了。\n", code.EndedSessions)
	}
	if !code.ProgramsKept {
		b.WriteString("他连着的外部程序（经 MCP）也都断开了。\n")
	}
	b.WriteString("\n")
	if publicURL != "" {
		fmt.Fprintf(&b, "打开这个地址设密码：\n  %s\n\n", code.Link)
	} else {
		fmt.Fprintf(&b, "在浏览器里打开主控的地址，后面接上这一段，设密码：\n  %s\n\n", code.Link)
	}
	fmt.Fprintf(&b, "只显示这一次，%s（%s）之前有效，用一次就作废。拿到它的人就能登录成这个账号。\n",
		code.ExpiresAt.Local().Format("2006-01-02 15:04"), code.ExpiresAt.UTC().Format(time.RFC3339))
	return b.String()
}
