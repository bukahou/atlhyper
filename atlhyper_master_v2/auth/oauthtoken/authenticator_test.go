package oauthtoken_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"AtlHyper/atlhyper_master_v2/auth/oauthtoken"
	"AtlHyper/atlhyper_master_v2/auth/oauthtoken/oauthtokentest"
	"AtlHyper/atlhyper_master_v2/database"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakeAccounts struct {
	mu         sync.Mutex
	identities map[string]int64 // issuer|subject → 用户 id
	users      map[int64]*database.User
	err        error
	lookups    []string
}

func (f *fakeAccounts) FindUserIDByIdentity(_ context.Context, issuer, subject string) (int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups = append(f.lookups, issuer+"|"+subject)
	if f.err != nil {
		return 0, false, f.err
	}
	id, ok := f.identities[issuer+"|"+subject]
	return id, ok, nil
}

func (f *fakeAccounts) GetUserByID(_ context.Context, id int64) (*database.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	user, ok := f.users[id]
	if !ok {
		return nil, nil
	}
	clone := *user
	return &clone, nil
}

func (f *fakeAccounts) setRole(id int64, role int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[id].Role = role
}

type harness struct {
	as       *oauthtokentest.AuthorizationServer
	clock    *fakeClock
	accounts *fakeAccounts
	auth     *oauthtoken.Authenticator
}

const memberID = 42

func newHarness(t *testing.T) *harness {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	as := oauthtokentest.Start(t)
	as.Now = clock.Now
	accounts := &fakeAccounts{
		identities: map[string]int64{oauthtokentest.Issuer + "|" + oauthtokentest.Subject: memberID},
		users: map[int64]*database.User{
			memberID: {ID: memberID, Username: "member-placeholder", Role: 1, Status: database.UserStatusActive, Kind: database.UserKindSocial},
		},
	}
	auth, err := oauthtoken.NewAuthenticator(oauthtoken.Config{
		Issuer: oauthtokentest.Issuer, JWKSURL: as.JWKSURL, Resource: oauthtokentest.Resource, RequiredScope: "read",
		Now: clock.Now,
	}, accounts)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{as: as, clock: clock, accounts: accounts, auth: auth}
}

func (h *harness) authenticate(token string) (oauthtoken.Caller, error) {
	return h.auth.Authenticate(context.Background(), token)
}

func claim(key string, value any) func(*oauthtokentest.Draft) {
	return func(d *oauthtokentest.Draft) { d.Claims[key] = value }
}

func dropClaim(key string) func(*oauthtokentest.Draft) {
	return func(d *oauthtokentest.Draft) { delete(d.Claims, key) }
}

func header(key string, value any) func(*oauthtokentest.Draft) {
	return func(d *oauthtokentest.Draft) { d.Header[key] = value }
}

func dropHeader(key string) func(*oauthtokentest.Draft) {
	return func(d *oauthtokentest.Draft) { delete(d.Header, key) }
}

// 签给本入口、带 read、未过期的令牌 → 按 iss + sub 认出成员，等级是库里的
func TestAuthenticate_Valid(t *testing.T) {
	h := newHarness(t)
	caller, err := h.authenticate(h.as.Token())
	if err != nil {
		t.Fatalf("有效令牌应通过: %v", err)
	}
	want := oauthtoken.Caller{UserID: memberID, Username: "member-placeholder", Level: 1, ClientID: oauthtokentest.ClientID,
		Scopes: []string{"read"}, ExpiresAt: h.clock.Now().Add(time.Hour)}
	if caller.UserID != want.UserID || caller.Username != want.Username || caller.Level != want.Level ||
		caller.ClientID != want.ClientID || strings.Join(caller.Scopes, " ") != "read" || !caller.ExpiresAt.Equal(want.ExpiresAt) {
		t.Errorf("caller = %+v, want %+v", caller, want)
	}
	if got := strings.Join(h.accounts.lookups, ","); got != oauthtokentest.Issuer+"|"+oauthtokentest.Subject {
		t.Errorf("应按配置的签发方 + 令牌的 sub 查外部身份，实际 %s", got)
	}
}

// 各种不该收的令牌都是「无效」（→ 401）
func TestAuthenticate_InvalidTokens(t *testing.T) {
	cases := []struct {
		name  string
		edits []func(*oauthtokentest.Draft)
		raw   string // 非空时不签，直接用它
	}{
		{name: "aud 末尾多斜杠", edits: []func(*oauthtokentest.Draft){claim("aud", oauthtokentest.Resource+"/")}},
		{name: "aud 是别的资源", edits: []func(*oauthtokentest.Draft){claim("aud", "https://other.example.com/mcp")}},
		{name: "aud 大小写不同", edits: []func(*oauthtokentest.Draft){claim("aud", "https://MCP.example.com/mcp")}},
		{name: "aud 有两个（含本入口）", edits: []func(*oauthtokentest.Draft){claim("aud", []string{oauthtokentest.Resource, "https://other.example.com/mcp"})}},
		{name: "缺 aud", edits: []func(*oauthtokentest.Draft){dropClaim("aud")}},
		{name: "iss 不对", edits: []func(*oauthtokentest.Draft){claim("iss", "https://evil.example.com")}},
		{name: "iss 末尾多斜杠", edits: []func(*oauthtokentest.Draft){claim("iss", oauthtokentest.Issuer+"/")}},
		{name: "过期（超过钟差）", edits: []func(*oauthtokentest.Draft){claim("exp", time.Date(2026, 12, 9, 9, 59, 0, 0, time.UTC).Unix())}},
		{name: "缺 exp", edits: []func(*oauthtokentest.Draft){dropClaim("exp")}},
		{name: "iat 在将来", edits: []func(*oauthtokentest.Draft){claim("iat", time.Date(2026, 12, 9, 10, 5, 0, 0, time.UTC).Unix())}},
		{name: "缺 iat", edits: []func(*oauthtokentest.Draft){dropClaim("iat")}},
		{name: "nbf 在将来", edits: []func(*oauthtokentest.Draft){claim("nbf", time.Date(2026, 12, 9, 10, 5, 0, 0, time.UTC).Unix())}},
		{name: "typ 是 JWT", edits: []func(*oauthtokentest.Draft){header("typ", "JWT")}},
		{name: "缺 typ", edits: []func(*oauthtokentest.Draft){dropHeader("typ")}},
		{name: "alg none", edits: []func(*oauthtokentest.Draft){func(d *oauthtokentest.Draft) { d.Method = jwt.SigningMethodNone }}},
		{name: "缺 kid", edits: []func(*oauthtokentest.Draft){dropHeader("kid")}},
		{name: "签名对不上（kid 对、私钥不对）", edits: []func(*oauthtokentest.Draft){func(d *oauthtokentest.Draft) { d.SignWith = "key-impostor" }}},
		{name: "缺 sub", edits: []func(*oauthtokentest.Draft){dropClaim("sub")}},
		{name: "缺 client_id", edits: []func(*oauthtokentest.Draft){dropClaim("client_id")}},
		{name: "不是 JWT", raw: "not-a-token"},
		{name: "空", raw: ""},
		{name: "过长", raw: strings.Repeat("a", 9000)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			// 阳性对照：同一个装置下默认令牌能过
			if _, err := h.authenticate(h.as.Token()); err != nil {
				t.Fatalf("阳性对照没过: %v", err)
			}
			token := c.raw
			if token == "" && c.name != "空" {
				token = h.as.Token(c.edits...)
			}
			_, err := h.authenticate(token)
			if !errors.Is(err, oauthtoken.ErrInvalidToken) {
				t.Fatalf("应为无效令牌，实际 %v", err)
			}
		})
	}
}

// HS256 用公钥集里公开的那一条当密钥（算法混淆）也不收
func TestAuthenticate_RejectsHMACWithPublicKey(t *testing.T) {
	h := newHarness(t)
	token := h.as.Token(func(d *oauthtokentest.Draft) {
		d.Method = jwt.SigningMethodHS256
		d.HMACKey = h.as.PublicKeyJSON(oauthtokentest.DefaultKeyID)
	})
	if _, err := h.authenticate(token); !errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("HS256 应为无效令牌，实际 %v", err)
	}
}

// 钟差之内的、typ 的另一种写法、aud 是只含本入口的数组、范围里多带别的 → 都收
func TestAuthenticate_AcceptsTolerableVariants(t *testing.T) {
	cases := map[string]func(*oauthtokentest.Draft){
		"刚过期（钟差内）":               claim("exp", time.Date(2026, 12, 9, 9, 59, 45, 0, time.UTC).Unix()),
		"iat 稍晚（钟差内）":            claim("iat", time.Date(2026, 12, 9, 10, 0, 15, 0, time.UTC).Unix()),
		"typ application/at+jwt": header("typ", "application/at+jwt"),
		"aud 是一个元素的数组":           claim("aud", []string{oauthtokentest.Resource}),
		"范围里多带别的":                claim("scope", "openid read profile"),
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			if _, err := h.authenticate(h.as.Token(edit)); err != nil {
				t.Fatalf("应通过: %v", err)
			}
		})
	}
}

// 令牌有效但不带要求的范围 → 范围不够（→ 403），不是无效
func TestAuthenticate_InsufficientScope(t *testing.T) {
	cases := map[string]func(*oauthtokentest.Draft){
		"缺 scope":        dropClaim("scope"),
		"只有别的范围":         claim("scope", "write"),
		"名字相近不算（reader）": claim("scope", "reader"),
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			_, err := h.authenticate(h.as.Token(edit))
			if !errors.Is(err, oauthtoken.ErrInsufficientScope) || errors.Is(err, oauthtoken.ErrInvalidToken) {
				t.Fatalf("应为范围不够，实际 %v", err)
			}
		})
	}
	// 过期又缺范围：先报无效（客户端该换令牌，而不是去要更多范围）
	h := newHarness(t)
	_, err := h.authenticate(h.as.Token(dropClaim("scope"), claim("exp", time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC).Unix())))
	if !errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("过期又缺范围应为无效，实际 %v", err)
	}
}

// 不认识的 kid：重取一次公钥集，重取后认得就通过；重取后仍不认得就是无效；重取限频
func TestAuthenticate_UnknownKeyID(t *testing.T) {
	h := newHarness(t)
	if _, err := h.authenticate(h.as.Token()); err != nil {
		t.Fatal(err)
	}
	if got := h.as.Fetches(); got != 1 {
		t.Fatalf("第一次用时取公钥集 1 次，实际 %d", got)
	}

	// 签发方换了新密钥：重取后认得
	h.as.Publish("key-2")
	h.clock.Advance(time.Minute)
	if _, err := h.authenticate(h.as.Token(header("kid", "key-2"), func(d *oauthtokentest.Draft) { d.SignWith = "key-2" })); err != nil {
		t.Fatalf("重取后认得新 kid 应通过: %v", err)
	}
	if got := h.as.Fetches(); got != 2 {
		t.Fatalf("不认识的 kid 应重取 1 次（共 2 次），实际 %d", got)
	}
	// 已认得的 kid 不再取
	if _, err := h.authenticate(h.as.Token()); err != nil {
		t.Fatal(err)
	}
	if got := h.as.Fetches(); got != 2 {
		t.Fatalf("认得的 kid 不应再取，实际 %d", got)
	}

	// 重取后仍不认得 → 无效
	h.clock.Advance(time.Minute)
	if _, err := h.authenticate(h.as.Token(header("kid", "key-9"), func(d *oauthtokentest.Draft) { d.SignWith = "key-9" })); !errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("重取后仍不认得应为无效，实际 %v", err)
	}
	if got := h.as.Fetches(); got != 3 {
		t.Fatalf("应重取 1 次（共 3 次），实际 %d", got)
	}
	// 紧接着又一个不认识的 kid：限频之内不再取，直接无效
	if _, err := h.authenticate(h.as.Token(header("kid", "key-8"), func(d *oauthtokentest.Draft) { d.SignWith = "key-8" })); !errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("限频之内不认识的 kid 应为无效，实际 %v", err)
	}
	if got := h.as.Fetches(); got != 3 {
		t.Fatalf("限频之内不应再取，实际共 %d 次", got)
	}
	// 过了限频的间隔：再遇到不认识的 kid 又可以重取
	h.as.Publish("key-8")
	h.clock.Advance(time.Minute)
	if _, err := h.authenticate(h.as.Token(header("kid", "key-8"), func(d *oauthtokentest.Draft) { d.SignWith = "key-8" })); err != nil {
		t.Fatalf("过了间隔重取后认得应通过: %v", err)
	}
	if got := h.as.Fetches(); got != 4 {
		t.Fatalf("过了间隔应重取（共 4 次），实际 %d", got)
	}
}

// 公钥集缓存不超过 1 小时：到时重取，签发方拿掉的公钥随之不再认
func TestAuthenticate_KeySetRefreshedHourly(t *testing.T) {
	h := newHarness(t)
	if _, err := h.authenticate(h.as.Token()); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(59 * time.Minute)
	if _, err := h.authenticate(h.as.Token()); err != nil {
		t.Fatal(err)
	}
	if got := h.as.Fetches(); got != 1 {
		t.Fatalf("1 小时之内不应重取，实际 %d 次", got)
	}
	h.as.Publish("key-2")
	h.as.Unpublish(oauthtokentest.DefaultKeyID)
	h.clock.Advance(2 * time.Minute)
	if _, err := h.authenticate(h.as.Token()); !errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("签发方拿掉的公钥过期后应不再认，实际 %v", err)
	}
	if got := h.as.Fetches(); got != 2 {
		t.Fatalf("超过 1 小时应重取 1 次（共 2 次），实际 %d", got)
	}
}

// 取不到公钥集：是「暂时无法校验」，不是令牌无效；间隔之内不反复去取
func TestAuthenticate_KeySetUnavailable(t *testing.T) {
	h := newHarness(t)
	h.as.SetFailing(true)
	_, err := h.authenticate(h.as.Token())
	if err == nil || errors.Is(err, oauthtoken.ErrInvalidToken) || errors.Is(err, oauthtoken.ErrNoMember) || errors.Is(err, oauthtoken.ErrInsufficientScope) {
		t.Fatalf("取不到公钥集应为暂时无法校验，实际 %v", err)
	}
	h.as.SetFailing(false)
	if _, err := h.authenticate(h.as.Token()); err == nil {
		t.Fatal("间隔之内不应再取，仍应失败")
	}
	if got := h.as.Fetches(); got != 1 {
		t.Fatalf("间隔之内只取 1 次，实际 %d", got)
	}
	h.clock.Advance(time.Minute)
	if _, err := h.authenticate(h.as.Token()); err != nil {
		t.Fatalf("恢复后过了间隔应通过: %v", err)
	}
}

// 公钥集里认不得的条目（别的类型、加密用、别的算法、太短）跳过，不影响认得的那把
func TestAuthenticate_SkipsUnusableKeys(t *testing.T) {
	h := newHarness(t)
	h.as.AddRawKey(`{"kty":"EC","crv":"P-256","kid":"ec-1","x":"f83OJ3D2xF1Bg8vub9tLe1gHMzV76e8Tus9uPHvRVEU","y":"x_FEzRu9m36HLN_tue659LNpXW6pCyStikYjKIWI5a0"}`)
	h.as.AddRawKey(`{"kty":"oct","kid":"oct-1","k":"c2VjcmV0LXBsYWNlaG9sZGVy"}`)
	h.as.AddRawKey(`{"kty":"XYZ","kid":"weird-1"}`)
	if _, err := h.authenticate(h.as.Token()); err != nil {
		t.Fatalf("认不得的条目应跳过: %v", err)
	}
	// 太短的 RSA 公钥列在公钥集里也不认
	h.as.Publish(oauthtokentest.WeakKeyID)
	h.clock.Advance(time.Minute)
	weak := h.as.Token(header("kid", oauthtokentest.WeakKeyID), func(d *oauthtokentest.Draft) { d.SignWith = oauthtokentest.WeakKeyID })
	if _, err := h.authenticate(weak); !errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("1024 位的公钥不应认，实际 %v", err)
	}
}

// 令牌有效，但认不出可用的成员 → 没有成员（→ 403）；查库失败是暂时无法校验
func TestAuthenticate_Members(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeAccounts)
	}{
		{"没有对应的外部身份", func(f *fakeAccounts) { f.identities = map[string]int64{} }},
		{"身份指向的账号不存在", func(f *fakeAccounts) { delete(f.users, memberID) }},
		{"成员停用", func(f *fakeAccounts) { f.users[memberID].Status = 0 }},
		{"是服务账号", func(f *fakeAccounts) { f.users[memberID].Kind = database.UserKindService }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			c.setup(h.accounts)
			_, err := h.authenticate(h.as.Token())
			if !errors.Is(err, oauthtoken.ErrNoMember) {
				t.Fatalf("应为没有成员，实际 %v", err)
			}
		})
	}

	h := newHarness(t)
	h.accounts.err = errors.New("database is locked")
	_, err := h.authenticate(h.as.Token())
	if err == nil || errors.Is(err, oauthtoken.ErrNoMember) || errors.Is(err, oauthtoken.ErrInvalidToken) {
		t.Fatalf("查库失败应为暂时无法校验，实际 %v", err)
	}
}

// 等级每次从库里读：改了等级，下一次就按新的
func TestAuthenticate_LevelReadEachTime(t *testing.T) {
	h := newHarness(t)
	token := h.as.Token()
	if caller, err := h.authenticate(token); err != nil || caller.Level != 1 {
		t.Fatalf("第一次: level=%d err=%v", caller.Level, err)
	}
	h.accounts.setRole(memberID, 2)
	if caller, err := h.authenticate(token); err != nil || caller.Level != 2 {
		t.Fatalf("改等级后: level=%d err=%v", caller.Level, err)
	}
}

// 配置缺项时创建失败
func TestNewAuthenticator_RequiresConfig(t *testing.T) {
	full := oauthtoken.Config{Issuer: oauthtokentest.Issuer, JWKSURL: "https://issuer.example.com/jwks", Resource: oauthtokentest.Resource, RequiredScope: "read"}
	if _, err := oauthtoken.NewAuthenticator(full, &fakeAccounts{}); err != nil {
		t.Fatalf("阳性对照: %v", err)
	}
	for name, mutate := range map[string]func(*oauthtoken.Config){
		"签发方":  func(c *oauthtoken.Config) { c.Issuer = "" },
		"公钥集":  func(c *oauthtoken.Config) { c.JWKSURL = "" },
		"资源地址": func(c *oauthtoken.Config) { c.Resource = "" },
		"范围":   func(c *oauthtoken.Config) { c.RequiredScope = "" },
	} {
		cfg := full
		mutate(&cfg)
		if _, err := oauthtoken.NewAuthenticator(cfg, &fakeAccounts{}); err == nil {
			t.Errorf("缺%s应失败", name)
		}
	}
	if _, err := oauthtoken.NewAuthenticator(full, nil); err == nil {
		t.Error("缺账号读取应失败")
	}
}
