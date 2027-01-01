package config

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"AtlHyper/model_v3/owncred"
	"AtlHyper/model_v3/owncred/owncredtest"
)

// oneProvider 只有一家时的写法
var oneProvider = map[string]string{
	"MASTER_PUBLIC_URL":         "https://atlhyper.example.com",
	"MASTER_OIDC_COOKIE_SECRET": "cookie-secret-placeholder-32-bytes-long",
	"MASTER_OIDC_ISSUER":        "https://accounts.google.com",
	"MASTER_OIDC_CLIENT_ID":     "google-client",
	"MASTER_OIDC_CLIENT_SECRET": "google-secret-placeholder",
	"MASTER_OIDC_PROVIDER_ID":   "google",
	"MASTER_OIDC_DISPLAY_NAME":  "Google",
}

// twoProviders 开两家，都写全了
var twoProviders = map[string]string{
	"MASTER_PUBLIC_URL":                  "https://atlhyper.example.com",
	"MASTER_OIDC_COOKIE_SECRET":          "cookie-secret-placeholder-32-bytes-long",
	"MASTER_OIDC_PROVIDERS":              "google, my-idp",
	"MASTER_OIDC_GOOGLE_ISSUER":          "https://accounts.google.com",
	"MASTER_OIDC_GOOGLE_CLIENT_ID":       "google-client",
	"MASTER_OIDC_GOOGLE_CLIENT_SECRET":   "google-secret-placeholder",
	"MASTER_OIDC_GOOGLE_DISPLAY_NAME":    "Google",
	"MASTER_OIDC_MY_IDP_ISSUER":          "https://id.example.com/tenant/v2.0",
	"MASTER_OIDC_MY_IDP_CLIENT_ID":       "idp-client",
	"MASTER_OIDC_MY_IDP_CLIENT_SECRET":   "idp-secret-placeholder",
	"MASTER_OIDC_MY_IDP_IDENTITY_KEY":    "https://old.example.com/",
	"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS": "Example.com, example.org",
	"MASTER_OIDC_MY_IDP_REAUTH_DAYS":     "7",
	"MASTER_OIDC_ALLOWED_DOMAINS":        "example.com",
	"MASTER_OIDC_COOKIE_SECURE":          "true", // 以前的变量：不起作用，也不算写错
}

// loadWith base 加上 change 之后读一次配置；change 里写成空的等于没写
func loadWith(t *testing.T, base, change map[string]string) (AppConfig, error) {
	t.Helper()
	clearEnv(t)
	setRequired(t)
	all := maps.Clone(base)
	maps.Copy(all, change)
	for name, value := range all {
		t.Setenv(name, value)
	}
	return Load()
}

// 开几家：次序照写的来，各有各的一组变量；没填的，按钮上的名字用上游名、身份键用 issuer
func TestLoad_SeveralProviders(t *testing.T) {
	c, err := loadWith(t, twoProviders, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []OIDCProvider{
		{Name: "google", Issuer: "https://accounts.google.com", ClientID: "google-client", ClientSecret: "google-secret-placeholder", DisplayName: "Google"},
		{Name: "my-idp", Issuer: "https://id.example.com/tenant/v2.0", ClientID: "idp-client", ClientSecret: "idp-secret-placeholder", DisplayName: "my-idp",
			IdentityKey: "https://old.example.com/", TrustedDomains: DomainList{"example.com", "example.org"}, ReauthDays: 7},
	}
	got := c.OIDC.Providers()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("读出来的是 %+v", got)
	}
	if !c.OIDC.Enabled() || c.OIDC.CookieSecret == "" || got[0].IdentityIssuer() != "https://accounts.google.com" || got[1].IdentityIssuer() != "https://old.example.com/" {
		t.Errorf("开着 = %v，身份键 %q、%q", c.OIDC.Enabled(), got[0].IdentityIssuer(), got[1].IdentityIssuer())
	}
}

// 换写法不换人：只有一家时的写法，与只列一家的新写法，读出来的是同一家、同一个身份键
func TestLoad_BothWaysOfWritingOneProviderAgree(t *testing.T) {
	before, err := loadWith(t, oneProvider, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := loadWith(t, map[string]string{
		"MASTER_PUBLIC_URL": oneProvider["MASTER_PUBLIC_URL"], "MASTER_OIDC_COOKIE_SECRET": oneProvider["MASTER_OIDC_COOKIE_SECRET"],
		"MASTER_OIDC_PROVIDERS": "google", "MASTER_OIDC_GOOGLE_ISSUER": "https://accounts.google.com",
		"MASTER_OIDC_GOOGLE_CLIENT_ID": "google-client", "MASTER_OIDC_GOOGLE_CLIENT_SECRET": "google-secret-placeholder", "MASTER_OIDC_GOOGLE_DISPLAY_NAME": "Google",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	old, now := before.OIDC.Providers(), after.OIDC.Providers()
	if len(old) != 1 || !reflect.DeepEqual(old, now) || old[0].IdentityIssuer() != "https://accounts.google.com" {
		t.Errorf("旧写法 %+v，新写法 %+v", old, now)
	}
}

// 没开外部登录：一家都没有
func TestLoad_NoProviders(t *testing.T) {
	c, err := loadWith(t, nil, nil)
	if err != nil || c.OIDC.Enabled() || len(c.OIDC.Providers()) != 0 {
		t.Errorf("%+v %v", c.OIDC.Providers(), err)
	}
}

// 写错的都起不来，而且说得出是哪一项
func TestLoad_ProvidersWrittenWrong(t *testing.T) {
	for label, c := range map[string]struct {
		base, change map[string]string
		want         []string
	}{
		"名字有大写":        {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": "Google,my-idp"}, []string{"MASTER_OIDC_PROVIDERS", "Google"}},
		"名字里有空格":       {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": "google,my idp"}, []string{"MASTER_OIDC_PROVIDERS", "my idp"}},
		"名字以横线开头":      {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": "google,-idp"}, []string{"MASTER_OIDC_PROVIDERS", "-idp"}},
		"同一家列了两遍":      {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": "google,my-idp,google"}, []string{"MASTER_OIDC_PROVIDERS", "google"}},
		"两个名字对着同一组变量":  {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": "google,my-idp,my_idp"}, []string{"MASTER_OIDC_PROVIDERS", "my_idp", "MASTER_OIDC_MY_IDP_"}},
		"写了却一家都没有":     {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": " , "}, []string{"MASTER_OIDC_PROVIDERS"}},
		"列了没给 issuer":  {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_ISSUER": ""}, []string{"MASTER_OIDC_MY_IDP_ISSUER"}},
		"没给客户端编号":      {twoProviders, map[string]string{"MASTER_OIDC_GOOGLE_CLIENT_ID": ""}, []string{"MASTER_OIDC_GOOGLE_CLIENT_ID"}},
		"没给客户端密钥":      {twoProviders, map[string]string{"MASTER_OIDC_GOOGLE_CLIENT_SECRET": ""}, []string{"MASTER_OIDC_GOOGLE_CLIENT_SECRET"}},
		"没给 Cookie 密钥": {twoProviders, map[string]string{"MASTER_OIDC_COOKIE_SECRET": ""}, []string{"MASTER_OIDC_COOKIE_SECRET"}},
		"Cookie 密钥太短":  {twoProviders, map[string]string{"MASTER_OIDC_COOKIE_SECRET": "short"}, []string{"MASTER_OIDC_COOKIE_SECRET"}},
		"没给对外地址":       {twoProviders, map[string]string{"MASTER_PUBLIC_URL": ""}, []string{"MASTER_PUBLIC_URL"}},
		"两家同一个 issuer": {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_ISSUER": "https://accounts.google.com", "MASTER_OIDC_MY_IDP_IDENTITY_KEY": ""},
			[]string{"MASTER_OIDC_GOOGLE_IDENTITY_KEY", "MASTER_OIDC_MY_IDP_IDENTITY_KEY"}},
		"身份键填成了另一家的": {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_IDENTITY_KEY": "https://accounts.google.com"},
			[]string{"MASTER_OIDC_GOOGLE_IDENTITY_KEY", "MASTER_OIDC_MY_IDP_IDENTITY_KEY"}},
		"信任的域名带着 @":         {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS": "@example.com"}, []string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS"}},
		"信任的域名写了通配":         {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS": "*.example.com"}, []string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS"}},
		"信任的域名不是 ASCII 的写法": {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS": "ban\u212A.example"}, []string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAINS", "xn--"}},
		"天数是负数":             {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_REAUTH_DAYS": "-1"}, []string{"MASTER_OIDC_MY_IDP_REAUTH_DAYS"}},
		"天数不是数":             {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_REAUTH_DAYS": "7d"}, []string{"MASTER_OIDC_MY_IDP_REAUTH_DAYS"}},
		"天数大得没有意义":          {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_REAUTH_DAYS": "366"}, []string{"MASTER_OIDC_MY_IDP_REAUTH_DAYS"}},
		"有一家写了没列进去":         {twoProviders, map[string]string{"MASTER_OIDC_PROVIDERS": "google"}, []string{"MASTER_OIDC_MY_IDP_ISSUER", "MASTER_OIDC_PROVIDERS"}},
		"某一家的变量名拼错":         {twoProviders, map[string]string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAIN": "example.com"}, []string{"MASTER_OIDC_MY_IDP_TRUSTED_DOMAIN"}},
		"两种写法混着":            {twoProviders, map[string]string{"MASTER_OIDC_ISSUER": "https://accounts.google.com"}, []string{"MASTER_OIDC_ISSUER", "MASTER_OIDC_PROVIDERS"}},
		"旧写法只剩一个名字也算混着":     {twoProviders, map[string]string{"MASTER_OIDC_PROVIDER_ID": "google"}, []string{"MASTER_OIDC_PROVIDER_ID", "MASTER_OIDC_PROVIDERS"}},
		"旧写法下另写了一家":         {oneProvider, map[string]string{"MASTER_OIDC_MICROSOFT_ISSUER": "https://id.example.com"}, []string{"MASTER_OIDC_MICROSOFT_ISSUER", "MASTER_OIDC_PROVIDERS"}},
		"旧写法下写了只有新写法才有的项":   {oneProvider, map[string]string{"MASTER_OIDC_REAUTH_DAYS": "7"}, []string{"MASTER_OIDC_REAUTH_DAYS", "MASTER_OIDC_PROVIDERS"}},
	} {
		t.Run(label, func(t *testing.T) {
			_, err := loadWith(t, c.base, c.change)
			if err == nil {
				t.Fatal("应启动失败")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("没有提到 %s：%v", want, err)
				}
			}
			if strings.Contains(err.Error(), "secret-placeholder") {
				t.Errorf("把密钥写进了报错：%v", err)
			}
		})
	}
}

// 每一家的客户端密钥都认得出是自己的凭据（页面与 AI 那边据此隐去）；别的几项不是
func TestProviderSecretsAreOwnCredentials(t *testing.T) {
	for _, suffix := range owncredtest.UnlistedIn(reflect.TypeFor[OIDCProvider]()) {
		if name := (OIDCProvider{Name: "my-idp"}).Variable(suffix); owncred.IsVariable(name) != (suffix == "CLIENT_SECRET") {
			t.Errorf("%s 算不算凭据：%v", name, owncred.IsVariable(name))
		}
	}
	if !owncred.IsVariable("MASTER_OIDC_GOOGLE_CLIENT_SECRET") || owncred.IsVariable("MASTER_OIDC_GOOGLE_CLIENT_ID") || owncred.IsVariable("SHOP_OIDC_GOOGLE_CLIENT_SECRET") {
		t.Error("按变量名认凭据认错了")
	}
}
