package externallogin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/federation"
	"github.com/bukahou/akasha/pkg/idp/sociallogin"

	"AtlHyper/common/logger"
)

var log = logger.Module("ExternalLogin")

// cookiePrefix 往返状态 cookie 的名字前缀
const cookiePrefix = "atlhyper_signin_"

// ExternalLogin 外部登录（对外 Facade）；没启用时是 nil，Providers 照常能用（返回空列表）
type ExternalLogin struct {
	cfg    Config
	social *sociallogin.SocialLogin
	// roundTrip 内核的出发与回调两个端点
	roundTrip *http.ServeMux

	stop context.CancelFunc
	done sync.WaitGroup
}

// NewExternalLogin 校验配置并装配；不访问网络（上游连不上不影响启动，见 Start）。
// 配置写错（地址不对、上游名不合规、密钥太短……）返回错误
func NewExternalLogin(cfg Config) (*ExternalLogin, error) {
	if cfg.IdentityKey == "" { // 内核把空的当成用上游名：以前的账号会全都认不出来
		return nil, errors.New("IdentityKey 为空")
	}
	m := &ExternalLogin{cfg: cfg, roundTrip: http.NewServeMux()}
	social, err := sociallogin.NewSocialLogin(sociallogin.Config{
		PublicURL:   cfg.PublicURL,
		Mount:       Mount,
		Secret:      cfg.CookieSecret,
		Upstreams:   []federation.OIDCUpstream{upstreamOf(cfg)},
		Accounts:    &socialAccounts{repo: cfg.Accounts, upstream: cfg.ProviderID},
		Policy:      account.Policy{Admit: cfg.Allowed.admit}, // 用户名用内核的默认：不起
		AfterSignIn: m.succeeded,
		Failed:      m.failed,
		Pages:       errorPages{},
		Logger:      log.Slog(),
	})
	if err != nil {
		return nil, err
	}
	m.social = social
	social.Register(m.roundTrip)
	return m, nil
}

// upstreamOf 上游的说明。Google 用内核给的那一组参数（它要带上「让用户选账号」，不然登着一个 Google 账号的人换不了账号），
// 别的照标准的来
func upstreamOf(cfg Config) federation.OIDCUpstream {
	u := federation.OIDCUpstream{IssuerURL: cfg.Issuer, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret}
	if cfg.Issuer == federation.GoogleIssuer {
		u = federation.Google(cfg.ClientID, cfg.ClientSecret)
	}
	u.Name, u.IdentityKey, u.CookiePrefix = cfg.ProviderID, cfg.IdentityKey, cookiePrefix
	return u
}

// CallbackURL 要在上游登记的回调地址（逐字一致）
func (c Config) CallbackURL() (string, error) {
	return federation.CallbackURLAt(c.PublicURL, Mount, c.ProviderID)
}

// displayNameOf 上游名 → 按钮上的名字。现在只有一家：账号上记着以前的名字的也是它
func (m *ExternalLogin) displayNameOf(string) string { return m.cfg.DisplayName }

// Start 开始在后台取上游的发现文档：取到之前外部登录暂时不能用，取不到就一直重试；取到之后定期重取
func (m *ExternalLogin) Start() {
	m.warnAboutTrailingSlash()
	ctx, cancel := context.WithCancel(context.Background())
	m.stop = cancel
	m.done.Go(func() { m.social.Run(ctx) })
}

// Stop 停掉后台任务，等它退出
func (m *ExternalLogin) Stop() {
	if m.stop == nil {
		return
	}
	m.stop()
	m.done.Wait()
}

// provider 一种外部登录方式
type provider struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// Available 现在能不能用：暂时连不上上游时为 false，恢复后自己变回来
	Available bool `json:"available"`
}

type providersResponse struct {
	Message string     `json:"message"`
	Data    []provider `json:"data"`
}

// Providers 登录页据此显示外部登录的按钮（没启用时 m 为 nil，返回空列表）
// GET /api/v2/auth/providers
func (m *ExternalLogin) Providers(w http.ResponseWriter, r *http.Request) {
	resp := providersResponse{Message: "获取成功", Data: []provider{}}
	if m != nil {
		resp.Data = append(resp.Data, provider{ID: m.cfg.ProviderID, DisplayName: m.cfg.DisplayName, Available: m.available(r.Context())})
	}
	writeJSON(w, http.StatusOK, resp)
}

// available 只有一个上游，它就绪就是能用
func (m *ExternalLogin) available(ctx context.Context) bool {
	for _, check := range m.social.Readiness() {
		if check.Probe(ctx) != nil {
			return false
		}
	}
	return true
}

// Begin 出发：种上往返状态的 cookie，跳到上游的登录页
// GET /api/v2/auth/federation/{provider}/start?next=/path
func (m *ExternalLogin) Begin(w http.ResponseWriter, r *http.Request) { m.roundTrip.ServeHTTP(w, r) }

// Finish 上游回来：核对、换身份、找到或建账号、建登录会话，跳到页面的回调页
// GET /api/v2/auth/federation/{provider}/callback
func (m *ExternalLogin) Finish(w http.ResponseWriter, r *http.Request) {
	m.roundTrip.ServeHTTP(w, r.WithContext(withVisit(r.Context())))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Warn("写响应失败", "err", err)
	}
}
