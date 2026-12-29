package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/caarlos0/env/v11"
)

const (
	oidcPrefix          = "MASTER_OIDC_"
	oidcProvidersKey    = oidcPrefix + "PROVIDERS"
	oidcCookieSecretKey = oidcPrefix + "COOKIE_SECRET"
	maxReauthDays       = 365 // 登录最长也不过这么久（sessionMaxLifetimeMax），再大没有意义
)

// OIDCConfig 外部登录：一个或几个标准的 OpenID Connect 服务。用的地方只看 Providers()，不管是哪一种写法。
//
//   - 几家：MASTER_OIDC_PROVIDERS=google,microsoft，每家一组 MASTER_OIDC_<名>_*（见 OIDCProvider）
//   - 只有一家时也可以写成 MASTER_OIDC_ISSUER、MASTER_OIDC_CLIENT_ID……这一组不带名字的；没有信任的域名、隔几天确认这两项
//
// 两种混着写、写了某一家却没列进去的，启动失败
type OIDCConfig struct {
	ProviderNames ProviderNames `env:"MASTER_OIDC_PROVIDERS"`
	// Named 按 ProviderNames 读出来的几家，由 Load 填
	Named []OIDCProvider `env:"-"`

	CookieSecret string `env:"MASTER_OIDC_COOKIE_SECRET"` // 凭证：登录往返的状态 cookie 的密钥（≥ 32 字节），几家共用

	// 只有一家时的写法；各项的意思见 OIDCProvider
	Issuer       string `env:"MASTER_OIDC_ISSUER"`
	ClientID     string `env:"MASTER_OIDC_CLIENT_ID"`
	ClientSecret string `env:"MASTER_OIDC_CLIENT_SECRET"` // 凭证：无默认值
	ProviderID   string `env:"MASTER_OIDC_PROVIDER_ID" envDefault:"sso"`
	DisplayName  string `env:"MASTER_OIDC_DISPLAY_NAME" envDefault:"SSO"`
	IdentityKey  string `env:"MASTER_OIDC_IDENTITY_KEY"`

	// AllowedEmails、AllowedDomains 逗号分隔：只许这些邮箱、这些域名（不含子域名）的人来申请，邮箱要信得过（那边说验证过，或见
	// OIDCProvider.TrustedDomains）；不在里面的直接拒绝、不建号。
	// 都不填 = 谁都能来申请。在里面不等于批准：每个新来的人都要管理员批准，要直接进来，在成员页预先批准他的邮箱。
	// 只管新来的人：已有账号的要挡在外面，在成员页停用他
	AllowedEmails  EmailList  `env:"MASTER_OIDC_ALLOWED_EMAILS"`
	AllowedDomains DomainList `env:"MASTER_OIDC_ALLOWED_DOMAINS"`
}

// OIDCProvider 其中一家；变量名是 MASTER_OIDC_<名>_ 加上标签里的，见 Variable
type OIDCProvider struct {
	// Name 上游名，进回调地址 <MASTER_PUBLIC_URL>/api/v2/auth/federation/<上游名>/callback，也跟在第三方账号的名字后面。
	// 改了就要去那边改登记的回调地址，用它登录着的人也要重新登录一次
	Name         string `env:"-"`
	Issuer       string `env:"ISSUER"`        // 它的发现文档里的 issuer，逐字节相同（末尾有没有斜杠也算）
	ClientID     string `env:"CLIENT_ID"`     // 在那边登记的 client_id
	ClientSecret string `env:"CLIENT_SECRET"` // 凭证：无默认值
	DisplayName  string `env:"DISPLAY_NAME"`  // 登录按钮上的名字；空 = 上游名
	// IdentityKey 记在每个外部身份上的签发方，和那边给的编号一起认人；空 = Issuer。
	// 平时不用填。只有那边换了 issuer 的地址、而人和编号都没变时才填：填原来的 issuer，以前的账号照旧认得出来。⛔ 定了不能改
	IdentityKey string `env:"IDENTITY_KEY"`
	// TrustedDomains 逗号分隔的域名（不含子域名）：那边不说邮箱验证过没有时，这些域名的邮箱也算数。空 = 只认那边说验证过的
	TrustedDomains DomainList `env:"TRUSTED_DOMAINS"`
	// ReauthDays 用这一家登录的人，每隔几天要回那边确认一次；0 = 不要
	ReauthDays int `env:"REAUTH_DAYS"`
}

// IdentityIssuer 记在外部身份上的签发方：没单独填 IdentityKey 就是 Issuer，原样（末尾的斜杠也不动，已有的外部身份是按原样存的）
func (p OIDCProvider) IdentityIssuer() string { return cmp.Or(p.IdentityKey, p.Issuer) }

// Variable 这一家的某一项写在哪个变量里（几家的写法）；item 是标签里的名字，如 ISSUER
func (p OIDCProvider) Variable(item string) string {
	return oidcPrefix + variablePart(p.Name) + "_" + item
}

// variablePart 上游名在变量名里的样子
func variablePart(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// Providers 现在开着的几家，次序照配置里的；没开外部登录时为空
func (c OIDCConfig) Providers() []OIDCProvider {
	switch {
	case len(c.Named) > 0:
		return c.Named
	case c.Issuer != "":
		return []OIDCProvider{{Name: c.ProviderID, DisplayName: c.DisplayName, Issuer: c.Issuer, IdentityKey: c.IdentityKey, ClientID: c.ClientID, ClientSecret: c.ClientSecret}}
	}
	return nil
}

// Enabled 是否启用
func (c OIDCConfig) Enabled() bool { return len(c.Providers()) > 0 }

// ProviderNames 开着哪几家（MASTER_OIDC_PROVIDERS），逗号分隔
type ProviderNames []string

// providerName 身份内核只认这几种字符。在这里先核对，是因为变量名由它得出：写错的话，下面报出来的就是一串不存在的变量
var providerName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// UnmarshalText 实现 encoding.TextUnmarshaler（env 解析时调用；变量为空时不调用）
func (l *ProviderNames) UnmarshalText(text []byte) error {
	var names []string
	byVariable := map[string]string{}
	for _, part := range strings.Split(string(text), ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if !providerName.MatchString(name) {
			return fmt.Errorf("%q 不能当上游名：只能用小写字母、数字、- 与 _，以字母或数字开头", name)
		}
		if other, taken := byVariable[variablePart(name)]; taken {
			return fmt.Errorf("%q 与 %q 重复：它们的变量都以 %s 开头", name, other, OIDCProvider{Name: name}.Variable(""))
		}
		byVariable[variablePart(name)] = name
		names = append(names, name)
	}
	if len(names) == 0 {
		return errors.New("里面一家都没有；不开外部登录就把这个变量去掉")
	}
	*l = names
	return nil
}

// oidcItems 每一家有哪几项（OIDCProvider 的标签）
var oidcItems = func() []string {
	var items []string
	for f := range reflect.TypeFor[OIDCProvider]().Fields() {
		if item := f.Tag.Get("env"); item != "-" {
			items = append(items, item)
		}
	}
	return items
}()

// oidcSingleItems 只有一家时的那一组，写在 MASTER_OIDC_ 后面（OIDCConfig 里的几个）
var oidcSingleItems = []string{"ISSUER", "CLIENT_ID", "CLIENT_SECRET", "PROVIDER_ID", "DISPLAY_NAME", "IDENTITY_KEY"}

// readProviders 按 ProviderNames 读出每一家；environ 是全部环境变量
func (c *OIDCConfig) readProviders(environ map[string]string) error {
	written := map[string]string{} // 写了内容的；写成空的按没写处理
	for key, value := range environ {
		if strings.HasPrefix(key, oidcPrefix) && value != "" {
			written[key] = value
		}
	}
	errs := c.misplaced(written)
	for _, name := range c.ProviderNames {
		p := OIDCProvider{Name: name}
		if err := env.ParseWithOptions(&p, env.Options{Environment: written, Prefix: p.Variable("")}); err != nil {
			errs = append(errs, withEnvKeys(err, reflect.TypeFor[OIDCProvider](), p.Variable("")))
			continue
		}
		p.DisplayName = cmp.Or(p.DisplayName, p.Name)
		c.Named = append(c.Named, p)
	}
	return errors.Join(errs...)
}

// misplaced 写了却用不上的：两种写法混着、有一家没列进去、名字拼错。用不上的多半是写漏了，照常启动的话要到有人登录不了才发现
func (c *OIDCConfig) misplaced(written map[string]string) []error {
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(written)) {
		listed := slices.ContainsFunc(c.ProviderNames, func(name string) bool {
			item, ours := strings.CutPrefix(key, OIDCProvider{Name: name}.Variable(""))
			return ours && slices.Contains(oidcItems, item)
		})
		rest := strings.TrimPrefix(key, oidcPrefix)
		single := slices.Contains(oidcSingleItems, rest)
		switch {
		case listed, single && len(c.ProviderNames) == 0:
		case single:
			errs = append(errs, fmt.Errorf("%s: 不能和 %s 一起写：每一家用自己的一组，如 %s", key, oidcProvidersKey, OIDCProvider{Name: c.ProviderNames[0]}.Variable("ISSUER")))
		case slices.Contains(oidcItems, rest):
			errs = append(errs, fmt.Errorf("%s: 这一项要按家写：先把上游名列进 %s，再写成 MASTER_OIDC_<名>_%s", key, oidcProvidersKey, rest))
		case slices.ContainsFunc(oidcItems, func(item string) bool { return strings.HasSuffix(rest, "_"+item) }):
			errs = append(errs, fmt.Errorf("%s: 这一家没有列在 %s 里；列进去，或把它的变量都去掉", key, oidcProvidersKey))
		case slices.ContainsFunc(c.ProviderNames, func(name string) bool { return strings.HasPrefix(key, OIDCProvider{Name: name}.Variable("")) }):
			errs = append(errs, fmt.Errorf("%s: 没有这一项；每一家有 %s", key, strings.Join(oidcItems, "、")))
		}
	}
	return errs
}

// validate 开着外部登录时，凭证类配置与对外地址必填：忘配时启动即失败，优于「默默登不进去」
func (c OIDCConfig) validate(publicURL string) []error {
	if !c.Enabled() {
		return nil
	}
	var errs []error
	required := func(key, value string) {
		if value == "" {
			errs = append(errs, fmt.Errorf("%s: 启用外部登录时必填", key))
		}
	}
	required("MASTER_PUBLIC_URL", publicURL)
	required(oidcCookieSecretKey, c.CookieSecret)
	if c.CookieSecret != "" && len(c.CookieSecret) < oidcCookieSecretMinBytes {
		errs = append(errs, fmt.Errorf("%s: 过短（需 ≥ %d 字节）", oidcCookieSecretKey, oidcCookieSecretMinBytes))
	}
	byKey := map[string]OIDCProvider{}
	for _, p := range c.Providers() {
		variable := p.Variable
		if len(c.Named) == 0 {
			variable = func(item string) string { return oidcPrefix + item }
		}
		required(variable("ISSUER"), p.Issuer)
		required(variable("CLIENT_ID"), p.ClientID)
		required(variable("CLIENT_SECRET"), p.ClientSecret)
		if p.ReauthDays < 0 || p.ReauthDays > maxReauthDays {
			errs = append(errs, fmt.Errorf("%s: 须在 0 到 %d 之间（隔几天，0 = 不要），实际 %d", variable("REAUTH_DAYS"), maxReauthDays, p.ReauthDays))
		}
		key := p.IdentityIssuer()
		if other, taken := byKey[key]; taken && key != "" {
			errs = append(errs, fmt.Errorf("%s、%s: 两家的身份键都是 %s（没单独填的就是 issuer）：编号相同的人会进同一个账号", other.Variable("IDENTITY_KEY"), p.Variable("IDENTITY_KEY"), key))
		}
		byKey[key] = p
	}
	return errs
}
