package externallogin

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/federation"
	"github.com/bukahou/akasha/pkg/idp/sociallogin"

	"AtlHyper/common/logger"
)

var log = logger.Module("ExternalLogin")

const (
	// cookiePrefix 往返状态 cookie 的名字前缀
	cookiePrefix = "atlhyper_signin_"
	// readinessPrefix 内核的就绪检查项的名字：它后面接上游名
	readinessPrefix = "upstream-"
)

// ExternalLogin 外部登录（对外 Facade）；没启用时是 nil，Providers 照常能用（返回空列表）
type ExternalLogin struct {
	cfg    Config
	social *sociallogin.SocialLogin
	// ready 上游名 → 它现在能不能用
	ready map[string]sociallogin.ReadinessCheck
	// roundTrip 内核的出发与回调两个端点
	roundTrip *http.ServeMux

	stop context.CancelFunc
	done sync.WaitGroup
}

// NewExternalLogin 校验配置并装配；不访问网络（上游连不上不影响启动，见 Start）。
// 配置写错（地址不对、上游名不合规、密钥太短……）返回错误
func NewExternalLogin(cfg Config) (*ExternalLogin, error) {
	m := &ExternalLogin{cfg: cfg, roundTrip: http.NewServeMux(), ready: map[string]sociallogin.ReadinessCheck{}}
	var upstreams []federation.OIDCUpstream
	for _, p := range cfg.Providers {
		if p.IdentityKey == "" { // 内核把空的当成用上游名：以前的账号会全都认不出来
			return nil, fmt.Errorf("上游 %s 的 IdentityKey 为空", p.ID)
		}
		upstreams = append(upstreams, upstreamOf(p))
	}
	social, err := sociallogin.NewSocialLogin(sociallogin.Config{
		PublicURL:   cfg.PublicURL,
		Mount:       Mount,
		Secret:      cfg.CookieSecret,
		Upstreams:   upstreams,
		Accounts:    accountsOfUpstreams{&socialAccounts{repo: cfg.Accounts, members: cfg.Members}, m.nameOfKey},
		Policy:      account.Policy{Admit: m.admit}, // 用户名用内核的默认：不起
		AfterSignIn: m.succeeded,
		Failed:      m.failed,
		Pages:       errorPages{},
		Logger:      log.Slog(),
	})
	if err != nil {
		return nil, err
	}
	m.social = social
	for _, check := range social.Readiness() {
		m.ready[strings.TrimPrefix(check.Name, readinessPrefix)] = check
	}
	social.Register(m.roundTrip)
	return m, nil
}

// upstreamOf 上游的说明。Google 用内核给的那一组参数（它要带上「让用户选账号」，不然登着一个 Google 账号的人换不了账号），
// 别的照标准的来
func upstreamOf(p Provider) federation.OIDCUpstream {
	u := federation.OIDCUpstream{IssuerURL: p.Issuer, ClientID: p.ClientID, ClientSecret: p.ClientSecret}
	if p.Issuer == federation.GoogleIssuer {
		u = federation.Google(p.ClientID, p.ClientSecret)
	}
	u.Name, u.IdentityKey, u.CookiePrefix = p.ID, p.IdentityKey, cookiePrefix
	return u
}

// CallbackURL 要在 providerID 那一家登记的回调地址（逐字一致）
func (c Config) CallbackURL(providerID string) (string, error) {
	return federation.CallbackURLAt(c.PublicURL, Mount, providerID)
}

// displayNameOf 上游名 → 按钮上的名字。名字已经不在配置里的（改过名，或以前的版本记的是主机名）：只开着一家就是那一家，
// 不然把记着的原样给出来
func (m *ExternalLogin) displayNameOf(upstream string) string {
	if p := m.provider(upstream); p != nil {
		return p.DisplayName
	}
	if len(m.cfg.Providers) == 1 {
		return m.cfg.Providers[0].DisplayName
	}
	return cmp.Or(upstream, "external") // 与 database.User.Label 里没有上游名时的写法相同
}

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

// button 登录页上的一个按钮
type button struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// Available 这一家现在能不能用：暂时连不上时为 false，恢复后自己变回来；各看各的
	Available bool `json:"available"`
}

type providersResponse struct {
	Message string   `json:"message"`
	Data    []button `json:"data"`
}

// Providers 登录页据此显示外部登录的按钮（没启用时 m 为 nil，返回空列表）
// GET /api/v2/auth/providers
func (m *ExternalLogin) Providers(w http.ResponseWriter, r *http.Request) {
	resp := providersResponse{Message: "获取成功", Data: []button{}}
	if m != nil {
		for _, p := range m.cfg.Providers {
			resp.Data = append(resp.Data, button{ID: p.ID, DisplayName: p.DisplayName, Available: m.available(r.Context(), p.ID)})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// available 只看这一家
func (m *ExternalLogin) available(ctx context.Context, providerID string) bool {
	check, known := m.ready[providerID]
	return known && check.Probe(ctx) == nil
}

// Begin 出发：种上往返状态的 cookie，跳到上游的登录页
// GET /api/v2/auth/federation/{provider}/start?next=/path
func (m *ExternalLogin) Begin(w http.ResponseWriter, r *http.Request) { m.roundTrip.ServeHTTP(w, r) }

// Finish 上游回来：核对、换身份、找到账号或占住名单里的一行、建登录会话，跳到页面的回调页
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
