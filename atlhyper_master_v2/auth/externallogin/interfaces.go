// Package externallogin 外部登录：用一个标准的 OpenID Connect 服务（Google、公司的身份系统……）登录网页。
//
// 对外只有 ExternalLogin（Facade）：后台任务的启停，与三个 HTTP 处理函数（Providers、Begin、Finish）。
// 往返的协议（state、nonce、PKCE、换票、验签）、「一个上游身份一个账号」、并发首次登录、资料刷新，都在身份内核
// github.com/bukahou/akasha/pkg/idp/sociallogin；本包只做本系统自己的几件：
//
//   - accounts.go   第三方账号的存储（实现内核的 account.Store），只看得见第三方那一种
//   - admission.go  谁能第一次登录建号（允许名单）
//   - outcome.go    成功建登录会话、失败带原因码回页面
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

// SessionStarter 给这个用户建一次网页登录，把刷新令牌写进 w 的 Cookie（由网关注入，免得本包反过来依赖网关）。
// 访问令牌不经地址传：页面到回调页后用刷新接口换
type SessionStarter func(w http.ResponseWriter, r *http.Request, user *database.User, in session.SignIn) error

// SignInRecorder 登录成功时把是谁交给调用方（网关用来记审计：回调请求本身的主体是访客、响应一律 302）
type SignInRecorder func(ctx context.Context, user *database.User)

// Config 装配外部登录要的
type Config struct {
	// PublicURL 用户打开本系统的地址（不带路径）；登记在上游的回调地址由它、Mount 与 ProviderID 算出
	PublicURL string
	// ProviderID 上游名：进地址（在上游登记过之后不能改）、日志，也跟在第三方账号的名字后面
	ProviderID string
	// DisplayName 登录按钮上的名字，如 Google
	DisplayName string
	// Issuer 上游发现文档里的 issuer，逐字节相同
	Issuer string
	// IdentityKey 记在每个外部身份上的签发方，和上游给的编号一起认人。定了不能改：改了，以前的账号就都认不出来
	IdentityKey  string
	ClientID     string
	ClientSecret string
	CookieSecret string // 往返状态 cookie 的密钥派生源，≥ 32 字节
	// Allowed 谁能第一次登录建号；空 = 谁都能（新账号是 0 级，与访客同权）
	Allowed AllowList
	// ClientIPHeader 记录登录地址时信任的头名，见 gateway/clientip
	ClientIPHeader string

	Accounts     database.SocialAccountRepository
	Users        UserReader
	StartSession SessionStarter
	OnSignIn     SignInRecorder // 可选
}
