// Package programaccess 让外部程序（Claude 这类 MCP 客户端）代表成员调本系统的 MCP 入口：程序来连接时，成员在本系统的页面登录、
// 点允许，本系统自己签令牌、自己核对，不依赖外部的授权服务器。
//
// 授权的往返、令牌、允许的记录都在身份内核 github.com/bukahou/akasha/pkg/idp/mcpaccess；本包把它装起来，再做本系统自己的几件：
//
//   - module.go      装配：签发方与 MCP 地址由 MASTER_PUBLIC_URL 算出，信任哪些程序，密钥，后台清理
//   - calls.go       一次调用是谁：核对令牌，按成员现在的等级；被拒的按原因记日志
//   - limits.go      授权端点：一个请求多长、一共留几个等人点允许的
//   - ask_every_time.go 授权端点：每次连接都要人点允许，允许过的也一样
//   - request.go     允许页：接着走、允许、拒绝
//   - reconfirm.go   用外部账号登录的成员该回那边确认了：连着的程序也不续
//   - connections.go 我的账号里的「已连接的程序」、断开；改口令、停用、删人时断开全部
//
// 权限只有「只读」一种；看得到多少由成员当时的等级决定。令牌只存哈希，每次调用都查库：断开、停用、降级下一次调用就生效。
package programaccess

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/bukahou/akasha/pkg/idp/mcpaccess"
	"github.com/bukahou/akasha/pkg/idp/store/sqlstore"

	"AtlHyper/atlhyper_master/auth/reconfirm"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	// EndpointPath MCP 入口的路径；成员在程序里填的地址是 <MASTER_PUBLIC_URL> 加上它
	EndpointPath = "/mcp"
	// IssuerPath 授权、令牌、撤销三个端点的路径前缀
	IssuerPath = "/oauth"
	// AuthorizePath 授权端点：人的浏览器来的，不登录就能来，每次写一行库（另外几处是程序来的）
	AuthorizePath = IssuerPath + "/authorize"
	// WellKnownPath 两份发现文件所在的路径前缀
	WellKnownPath = "/.well-known"
	// PagePath 允许页（网页的一页）：正常时带着 RequestParam，连接走不下去时带着 FailedParam
	PagePath     = "/connect"
	RequestParam = "request"
	FailedParam  = "failed"
	// ScopeRead 唯一的一种权限
	ScopeRead = "read"
)

// DefaultTrustedPrograms 不用配置就信任的程序：网页版、桌面版、手机版 Claude 与 Claude Code 的说明文件都在这个前缀下
const DefaultTrustedPrograms = "https://claude.ai/oauth/"

// Users 成员现在是什么状态、什么等级
type Users interface {
	GetByID(ctx context.Context, id int64) (*database.User, error)
}

// WaitingRequests 等人点允许的连接请求：数有几个、清过期的（内核自己的存储不给这两样）
type WaitingRequests interface {
	// Count 一共几个，其中到 now 已经过期的几个
	Count(ctx context.Context, now time.Time) (all, expired int, err error)
	DeleteExpired(ctx context.Context, now time.Time) error
}

// DocumentTransport 取程序的说明文件时怎么连到对方；零值 = 只连公网地址、用系统根证书（测试换成本机的）
type DocumentTransport = mcpaccess.DocumentTransport

// Config 装配要的
type Config struct {
	// DB 放身份内核自己的表（迁移 00111）
	DB *sql.DB
	// Dialect 那几张表用哪种写法，要与 DB 是同一种数据库（database.Engine.KernelDialects）
	Dialect sqlstore.Dialect
	Users   Users
	Waiting WaitingRequests
	// RootKey 派生密钥用的根密钥（MASTER_ENCRYPTION_KEY）。换掉它：正开着的允许页要重来，已经连着的不受影响
	RootKey string
	// Enabled 打开 MCP 入口；关着时只有断开与清除能用（以前开过的话，库里还有记录）
	Enabled bool
	// PublicURL 用户打开本系统的地址，只有协议与域名；必须是 https，只有本机可以用 http
	PublicURL string
	// TrustedPrograms 默认的之外再信任哪些程序：它们说明文件的网址的前缀
	TrustedPrograms []string
	Transport       DocumentTransport
	// Reconfirm 用外部账号登录的成员，隔几天要回那边确认一次；nil = 不管
	Reconfirm *reconfirm.Schedule
}

// Caller 一次调用是谁
type Caller struct {
	// User 这个成员现在的样子（刚从库里读的）
	User *database.User
	// ProgramID 哪个程序：它说明文件的网址
	ProgramID string
}

// 调用方按这几个判断，⛔ 不看文字
var (
	// ErrNotEnabled 没有打开 MCP 入口
	ErrNotEnabled = errors.New("没有打开 MCP 入口")
	// ErrRequestExpired 这次连接过期了（从程序发起算起 10 分钟），或地址不对
	ErrRequestExpired = errors.New("这次连接已经过期")
	// ErrPromptChanged 看到的不作数了：在允许页上停了超过 5 分钟，或要的权限变了。要重新看一遍
	ErrPromptChanged = errors.New("允许页的内容已经不作数")
	// ErrRequestInvalid 程序发来的请求不对，或不信任它
	ErrRequestInvalid = errors.New("程序发来的请求不对，或不信任它")
	// ErrProgramUnavailable 读不到程序的说明文件，或内容不合格
	ErrProgramUnavailable = errors.New("读不到程序的说明文件")
	// ErrNoCaller 不是经 Protect 进来的，或成员刚刚不能用了
	ErrNoCaller = errors.New("没有认出是谁在调")
)
