// Package localaccounts 本地账号：账号密码登录，凭寄到邮箱的验证码或注册链接设口令，改口令、改名字、补邮箱，确认是本人，与管理员的发链接、解锁、删除。
//
// 规则（口令哈希与要求、连续输错锁定、登录过的设备、验证码与设定码）都在身份内核 github.com/bukahou/akasha/pkg/idp/localaccount；
// 谁能来只看成员名单（auth/membership）。本包把内核装起来，再做本系统自己的几件：
//
//   - module.go     装配：策略、密钥、存储、后台清理
//   - users.go      本地账号的读写（交给内核的几个小接口），只看得见本地那一种
//   - passwords.go  记下一次登录比对的是哪一份口令；第一次设口令时占住名单里的那一行
//   - sessions.go   登录成功建我们自己的会话，之后再比一次口令；内核要踢会话时踢的也是它
//   - sign_in.go    登录、凭设定码设口令、确认是本人
//   - mail_code.go  凭寄到邮箱的验证码设口令：第一次来与忘了是同一条路
//   - own_account.go、own_email.go 本人的账号：能改哪几样，改口令、改名字、没有邮箱的补一个
//   - admin.go      管理员那一面；谁能对谁做，由调用方（api/operations）先判
//   - first_admin.go 启动时建第一个管理员
//   - lockout.go    成员页要的「设没设密码、锁到什么时候」
//   - events.go     内核的事件写进日志
//
// 第三方账号没有口令，对这里不存在：给它发设定码会得到「没有这个用户」。
package localaccounts

import (
	"context"
	"database/sql"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"
	"github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"

	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/store/database"
)

// SetPasswordPath 凭设定码设口令的页面。登录名与码放在地址的片段里（片段不发往服务器、不进访问日志）
const SetPasswordPath = "/set-password"

// MinPasswordLength 新设的口令最短几个字符（已有的不受影响）
const MinPasswordLength = 12

// hashConcurrency 同时算几个口令哈希：一次约 19 MiB、占满一个核几十毫秒。主控的内存上限按它留；多出来的排队，超过 5 秒回「太忙」
const hashConcurrency = 2

// Sessions 网页登录的会话（auth/session.Manager 满足）
type Sessions interface {
	Start(ctx context.Context, user *database.User, in session.SignIn) (*session.Tokens, error)
	Replace(ctx context.Context, sessionID string, user *database.User, in session.SignIn) (*session.Tokens, error)
	Revoke(ctx context.Context, sessionID, reason string) error
	RevokeUser(ctx context.Context, userID int64, reason string) (int64, error)
	RevokeOthers(ctx context.Context, userID int64, keepID, reason string) (int64, error)
	ConfirmedRecently(at time.Time) bool
	RevokeCreatedBefore(ctx context.Context, before time.Time, reason string) (int64, error)
}

// Roster 成员名单里设口令要的（auth/membership.Membership 满足）
type Roster interface {
	Find(ctx context.Context, on database.Queryer, email string) (membership.Standing, error)
	RegisterLocal(ctx context.Context, on database.Queryer, userID int64, email string) error
}

// Mail 给成员寄信（auth/accountmail.Mailer 满足）
type Mail interface {
	localaccount.MessageSender
	localaccount.MessageAvailability
	// Configured 配齐了发件服务器没有
	Configured(ctx context.Context) (bool, error)
	// HasRoom 这种信这一个小时还寄不寄得了
	HasRoom(ctx context.Context, kind accountmail.Kind) (bool, error)
	// LaterUnhurried 放到请求之外，随机等一会儿（最长 accountmail.MaxDelay）再做；Wait 等它们做完
	LaterUnhurried(ctx context.Context, what string, job func(ctx context.Context) error)
	Wait(ctx context.Context) error
}

// Config 装配本地账号要的
type Config struct {
	// DB 放身份内核自己的表（迁移 00110）
	DB *sql.DB
	// Dialect 那几张表用哪种写法，要与 DB 是同一种数据库（database.Engine.KernelDialects）
	Dialect  sqlstore.Dialect
	Users    database.LocalAccountRepository
	Sessions Sessions
	// Roster 成员名单：谁能凭寄到邮箱的码设口令；设了第一个口令就算注册过
	Roster Roster
	// Mail 寄验证码；nil = 这个进程不寄信（命令行），与没配发件服务器一样
	Mail Mail
	// RootKey 派生设定码与设备凭据的密钥用的根密钥（MASTER_ENCRYPTION_KEY），PreviousRootKeys 轮换时的旧密钥（MASTER_ENCRYPTION_PREVIOUS_KEYS）：
	// 旧的还留着时，换之前发出去的设定码与登录过的设备照旧认；拿掉之后，没用掉的设定码作废、每台设备要重新登录一次才又算登录过的
	RootKey          string
	PreviousRootKeys []string
	// SourceKnown 请求的来源地址认得准（配了 MASTER_GATEWAY_CLIENT_IP_HEADER）。认不准时不按来源锁：
	// 都经同一个入口代理进来的话，看到的是同一个地址，会把所有人一起锁住
	SourceKnown bool
	// PublicURL 用户打开本系统的地址，拼设口令的链接用；空 = 链接只有路径，由页面补上它自己的地址
	PublicURL string
	// CredentialsReplaced 一个人的口令换了，或被管理员收回（本人改口令、凭设定码设口令、按「怀疑被盗」重置），他以前的登录也都退出之后调：
	// 他连着的外部程序不随网页会话一起失效，要在这里断开。返回错误 = 没断干净（口令已经换好了），交给调用方照实说。nil = 没有这样的程序
	CredentialsReplaced func(ctx context.Context, userID int64) error
	// Now 时钟；nil 用 time.Now
	Now func() time.Time
}

// Client 从哪里、哪台设备来的请求
type Client struct {
	// Address 客户端地址（shared/clientip 给的）；认不出时可以是空串
	Address string
	// Device 浏览器里存着的「登录过的设备」凭据；没有为空
	Device localaccount.DeviceCredentials
}

// Login 本人现在用着的这条登录
type Login struct {
	UserID    int64
	SessionID string
	// AuthenticatedAt 这次登录是什么时候认证的（补邮箱时看是不是刚确认过是本人）；零值 = 不知道
	AuthenticatedAt time.Time
}

// SignedIn 登录好了：会话的令牌，与这台设备该存的凭据
type SignedIn struct {
	Tokens *session.Tokens
	Device localaccount.DeviceCredentials
}

// PasswordChanged 本人改好了口令：没有登录着的了，这台也要用新口令登录
type PasswordChanged struct {
	// Device 这台设备该存的凭据：换口令之前签的都不再认，不换的话它就不算登录过的了
	Device localaccount.DeviceCredentials
	// SessionsKept、ProgramsKept 同 PasswordSet
	SessionsKept, ProgramsKept bool
}

// PasswordSet 凭码设好了口令
type PasswordSet struct {
	// SignedIn 这台设备登录好了；nil = 口令设好了，但这台没登录上，要用新口令登录
	SignedIn *SignedIn
	// SessionsKept 以前的登录没退出成，可能还能用，要再退一次；ProgramsKept 他连着的外部程序没断干净，要再断一次
	SessionsKept, ProgramsKept bool
}

// SetupCode 一个刚发出来的设定码：⛔ 只在这一个响应里出现，不进日志与审计
type SetupCode struct {
	Username  string // 设口令时填的登录名：账号名，没有账号名的是邮箱
	Code      string
	Link      string // 打开就填好登录名与码的地址；没配 PublicURL 时只有路径
	ExpiresAt time.Time
	// 下面三项只在按「怀疑被盗」重置时有：退出了几条登录；以前的登录没退出成，可能还能用；他连着的外部程序没断干净
	EndedSessions              int
	SessionsKept, ProgramsKept bool
}

// Rules 页面照着说的几个数
type Rules struct {
	MinPasswordLength int
	MaxPasswordLength int
	SetupCodeTTL      time.Duration
	// LockThreshold 连续错几次起暂时锁住，MaxLockout 最长锁多久
	LockThreshold int
	MaxLockout    time.Duration
	// CodeDigits 寄到邮箱的验证码几位，CodeTTL 管多久，CodeResend 寄过之后隔多久能再寄
	CodeDigits          int
	CodeTTL, CodeResend time.Duration
}

// AccountState 成员页上一个本地账号的状态
type AccountState struct {
	// LockedUntil 锁到什么时候；零值 = 没锁
	LockedUntil time.Time
}
