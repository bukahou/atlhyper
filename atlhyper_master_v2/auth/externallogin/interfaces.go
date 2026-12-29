// Package externallogin 外部登录：用一个或几个标准的 OpenID Connect 服务（Google、公司的身份系统……）登录网页。
// 几家互不相干：同一个人在两家是两个账号，一家连不上不影响另一家。
//
// 对外只有 ExternalLogin（Facade）：后台任务的启停，与三个 HTTP 处理函数（Providers、Begin、Finish）。
// 往返的协议（state、nonce、PKCE、换票、验签）、「一个上游身份一个账号」、并发首次登录、资料刷新，都在身份内核
// github.com/bukahou/akasha/pkg/idp/sociallogin；本包只做本系统自己的几件：
//
//   - accounts.go   第三方账号的存储（实现内核的 account.Store），只看得见第三方那一种
//   - trusted_email.go 哪些邮箱信得过
//   - admission.go  谁能来申请（允许名单）
//   - approval.go   第一次来的人要管理员批准；预先批准的直接进
//   - outcome.go    成功建登录会话、失败带原因码回页面
//   - refused.go    没让进来的人，告诉他用的是哪个账号（只给他本人看一次）
//
// 第三方账号与本地账号互不相通：不按邮箱找已有的账号，也没有口令。
package externallogin

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
)

// Mount 两个端点的路径前缀：出发 <Mount>/federation/{provider}/start，上游回来 <Mount>/federation/{provider}/callback
const Mount = "/api/v2/auth"

// UserReader 建会话要的完整的账号
type UserReader interface {
	GetUserByID(ctx context.Context, id int64) (*database.User, error)
}

// Applicants 第一次来、还没批准的人（database.ApplicantRepository 满足）
type Applicants interface {
	RecordAttempt(ctx context.Context, id int64) error
	UsePreapproval(ctx context.Context, id int64, email string) (*database.PreapprovedEmail, error)
}

// SessionStarter 给这个用户建一次网页登录，把刷新令牌写进 w 的 Cookie（由网关注入，免得本包反过来依赖网关）。
// 访问令牌不经地址传：页面到回调页后用刷新接口换
type SessionStarter func(w http.ResponseWriter, r *http.Request, user *database.User, in session.SignIn) error

// Recorder 把一次登录的结果交给调用方（网关用来记审计：回调请求本身的主体是访客、响应一律 302）
type Recorder interface {
	// SignedIn 登录成功
	SignedIn(ctx context.Context, user *database.User)
	// Preapproved 他在预先批准的名单里，这一次放他进来了（之后还有一次 SignedIn）
	Preapproved(ctx context.Context, user *database.User, used *database.PreapprovedEmail)
	// Applied 第一次来，申请已经记下
	Applied(ctx context.Context, user *database.User)
	// Refused 没让进来，reason 见 Reasons；知道是谁时 user 非 nil
	Refused(ctx context.Context, user *database.User, reason string)
}

// Provider 一家上游
type Provider struct {
	// ID 上游名：进地址（在上游登记过之后不能改）、日志，也跟在第三方账号的名字后面；几家各不相同
	ID string
	// DisplayName 登录按钮上的名字，如 Google
	DisplayName string
	// Issuer 上游发现文档里的 issuer，逐字节相同
	Issuer string
	// IdentityKey 记在每个外部身份上的签发方，和上游给的编号一起认人；几家各不相同（配置加载时核对）。
	// 定了不能改：改了，以前的账号就都认不出来
	IdentityKey  string
	ClientID     string
	ClientSecret string
	// TrustedDomains 上游没说验证过时，哪些域名的邮箱也算数（小写，不含子域名）；空 = 只认说验证过的
	TrustedDomains []string
}

// Config 装配外部登录要的
type Config struct {
	// PublicURL 用户打开本系统的地址（不带路径）；登记在上游的回调地址由它、Mount 与上游名算出
	PublicURL string
	// Providers 开着哪几家，登录页的按钮照这个次序
	Providers    []Provider
	CookieSecret string // 往返状态 cookie 的密钥派生源，≥ 32 字节，几家共用
	// Allowed 谁能来申请；空 = 谁都能。在里面不等于批准，见 Applicants
	Allowed AllowList
	// ClientIPHeader 记录登录地址时信任的头名，见 gateway/clientip
	ClientIPHeader string

	Accounts     database.SocialAccountRepository
	Applicants   Applicants
	Users        UserReader
	StartSession SessionStarter
	Recorder     Recorder
}
