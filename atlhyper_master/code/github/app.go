// atlhyper_master_v2/github/app.go
// GitHub App 身份：JWT 签名、安装令牌（缓存、到期前刷新）、安装管理与安装范围里的仓库（go-github）。
// 读仓库的代码在 codehost（githubhost 用这里给的 InstallationHTTPClient 认证）
package github

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	gh "github.com/google/go-github/v93/github"

	"AtlHyper/common/logger"

	"github.com/golang-jwt/jwt/v5"
)

var log = logger.Module("GitHub")

// httpTimeout 每个请求的总时限
const httpTimeout = 30 * time.Second

// clientImpl GitHub 客户端实现
type clientImpl struct {
	cfg        Config
	privateKey *rsa.PrivateKey
	app        *gh.Client   // 以 App JWT 身份（/app/…）
	inst       *gh.Client   // 以安装令牌身份（安装范围里的仓库）
	instHTTP   *http.Client // 同上，交给 codehost
	now        func() time.Time

	// Installation Token 缓存
	mu              sync.RWMutex
	installationID  int64
	installToken    string
	installTokenExp time.Time
	appOwner        string // GetAppOwner 的缓存
}

var (
	_ Client              = (*clientImpl)(nil)
	_ InstallationManager = (*clientImpl)(nil)
)

// NewClient 创建 GitHub 客户端
func NewClient(cfg Config) (Client, error) {
	c, err := newClient(cfg, http.DefaultTransport, "")
	if err != nil {
		return nil, err
	}
	return c, nil
}

// newClient baseURL 为空 = api.github.com（测试换成假的）
func newClient(cfg Config, base http.RoundTripper, baseURL string) (*clientImpl, error) {
	c := &clientImpl{cfg: cfg, now: time.Now}
	if cfg.PrivateKeyPath != "" {
		key, err := loadPrivateKey(cfg.PrivateKeyPath)
		if err != nil {
			return nil, fmt.Errorf("加载 GitHub Private Key 失败: %w", err)
		}
		c.privateKey = key
		log.Info("GitHub App Private Key 加载成功")
	}
	opts := func(t http.RoundTripper) []gh.ClientOptionsFunc {
		o := []gh.ClientOptionsFunc{gh.WithHTTPClient(&http.Client{Transport: t, Timeout: httpTimeout}), gh.WithUserAgent("AtlHyper")}
		if baseURL != "" {
			o = append(o, gh.WithURLs(&baseURL, &baseURL))
		}
		return o
	}
	var err error
	if c.app, err = gh.NewClient(opts(&bearerTransport{base: base, token: func(context.Context) (string, error) { return c.signJWT() }})...); err != nil {
		return nil, err
	}
	instTransport := &bearerTransport{base: base, token: c.GetInstallationToken}
	c.instHTTP = &http.Client{Transport: instTransport, Timeout: httpTimeout}
	if c.inst, err = gh.NewClient(opts(instTransport)...); err != nil {
		return nil, err
	}
	return c, nil
}

// bearerTransport 每个请求带上令牌（App JWT 或安装令牌）；取令牌失败时不发请求
type bearerTransport struct {
	base  http.RoundTripper
	token func(ctx context.Context) (string, error)
}

func (t *bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.token(req.Context())
	if err != nil {
		return nil, err
	}
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(r)
}

// InstallationHTTPClient 以安装令牌认证的 HTTP 客户端（读仓库的 codehost 用）
func (c *clientImpl) InstallationHTTPClient() *http.Client { return c.instHTTP }

// AuthURL 生成 GitHub App 安装 URL（用户安装 App 并授权仓库）
func (c *clientImpl) AuthURL(state string) string {
	return "https://github.com/apps/" + c.cfg.AppSlug + "/installations/new?state=" + state
}

// SetInstallationID 设置 Installation ID（从数据库恢复）
func (c *clientImpl) SetInstallationID(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.installationID = id
}

// signJWT 生成 GitHub App JWT（有效期 10 分钟）
func (c *clientImpl) signJWT() (string, error) {
	if c.privateKey == nil {
		return "", fmt.Errorf("private key not loaded")
	}
	now := c.now()
	claims := jwt.MapClaims{
		"iat": jwt.NewNumericDate(now.Add(-60 * time.Second)), // 允许时钟偏差
		"exp": jwt.NewNumericDate(now.Add(10 * time.Minute)),
		"iss": c.cfg.AppID,
	}
	return jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(c.privateKey)
}

// tokenRefreshBefore 安装令牌到期前多久就换新的
const tokenRefreshBefore = 5 * time.Minute

// GetInstallationToken 获取 Installation Token（缓存，到期前 5 分钟刷新）
func (c *clientImpl) GetInstallationToken(ctx context.Context) (string, error) {
	c.mu.RLock()
	if c.installToken != "" && c.now().Before(c.installTokenExp.Add(-tokenRefreshBefore)) {
		token := c.installToken
		c.mu.RUnlock()
		return token, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.installToken != "" && c.now().Before(c.installTokenExp.Add(-tokenRefreshBefore)) {
		return c.installToken, nil
	}
	if c.installationID == 0 {
		return "", errors.New("no installation ID configured")
	}
	tok, _, err := c.app.Apps.CreateInstallationToken(ctx, c.installationID, nil)
	if err != nil {
		return "", fmt.Errorf("获取 Installation Token 失败: %w", err)
	}
	if tok.GetToken() == "" {
		return "", errors.New("获取 Installation Token 失败: 回的令牌为空")
	}
	c.installToken, c.installTokenExp = tok.GetToken(), tok.GetExpiresAt().Time
	log.Info("Installation Token 已刷新", "expiresAt", c.installTokenExp.Format(time.RFC3339))
	return c.installToken, nil
}

// GetAppOwner 查询 App 的所有者账号（GET /app）；所有者不会变，成功后缓存
func (c *clientImpl) GetAppOwner(ctx context.Context) (string, error) {
	c.mu.RLock()
	cached := c.appOwner
	c.mu.RUnlock()
	if cached != "" {
		return cached, nil
	}
	app, _, err := c.app.Apps.Get(ctx, "")
	if err != nil {
		return "", fmt.Errorf("获取 App 信息失败: %w", err)
	}
	login := app.GetOwner().GetLogin()
	if login == "" {
		return "", errors.New("App 信息里没有所有者账号")
	}
	c.mu.Lock()
	c.appOwner = login
	c.mu.Unlock()
	return login, nil
}

// GetInstallationAccount 通过 App JWT 查询 Installation 关联的账号
func (c *clientImpl) GetInstallationAccount(ctx context.Context, installationID int64) (string, error) {
	inst, _, err := c.app.Apps.GetInstallation(ctx, installationID)
	if err != nil {
		return "", fmt.Errorf("获取 installation 信息失败: %w", err)
	}
	return inst.GetAccount().GetLogin(), nil
}

// ListInstallations 通过 App JWT 查询所有安装（用于自动检测已有安装）
func (c *clientImpl) ListInstallations(ctx context.Context) ([]Installation, error) {
	list, _, err := c.app.Apps.ListInstallations(ctx, &gh.ListOptions{PerPage: 100})
	if err != nil {
		return nil, fmt.Errorf("获取 installations 列表失败: %w", err)
	}
	out := make([]Installation, 0, len(list))
	for _, in := range list {
		out = append(out, Installation{InstallationID: in.GetID(), AccountLogin: in.GetAccount().GetLogin()})
	}
	return out, nil
}

// ListRepos 安装范围里的仓库（一页 100 个）
func (c *clientImpl) ListRepos(ctx context.Context, _ int64) ([]Repository, error) {
	list, _, err := c.inst.Apps.ListRepos(ctx, &gh.ListOptions{PerPage: 100})
	if err != nil {
		return nil, fmt.Errorf("列安装范围里的仓库失败: %w", err)
	}
	out := make([]Repository, 0, len(list.Repositories))
	for _, r := range list.Repositories {
		out = append(out, Repository{FullName: r.GetFullName(), DefaultBranch: r.GetDefaultBranch(), Private: r.GetPrivate()})
	}
	return out, nil
}

// loadPrivateKey 从 PEM 文件加载 RSA 私钥
func loadPrivateKey(path string) (*rsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		pkcs8Key, err2 := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err2 != nil {
			return nil, fmt.Errorf("PKCS1: %w, PKCS8: %w", err, err2)
		}
		rsaKey, ok := pkcs8Key.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("key is not RSA")
		}
		return rsaKey, nil
	}
	return key, nil
}
