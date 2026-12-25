package scrub

import (
	"encoding/base64"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/agentsdk/clustertoken"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
)

// 夹具里的「凭据」全部是假的：取自厂商文档的示例值、全 x 的串、example.com，部分在运行时拼出（源码里没有完整的令牌字面值）

func fakeJWT(claims string) string {
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + enc.EncodeToString([]byte(claims)) + "." + strings.Repeat("x", 20)
}

func pemBlock(label, body string) string {
	return "-----BEGIN " + label + "-----\n" + body + "\n-----END " + label + "-----"
}

// 每种形状两条假样本：都要被换掉，占位带类别，计数对得上；上下文（主机名、用户名）照留
func TestTextReplacesEachKind(t *testing.T) {
	cases := []struct {
		kind   Kind
		in     string
		want   string // 换完的整串；空 = 只核对占位与「原值不在」
		secret string // 换完后不该再出现的那一段
	}{
		{KindURLUserinfo, "dial postgres://app:pa55-placeholder@db.example.com:5432/app failed",
			"dial postgres://app:<REDACTED:url_userinfo>@db.example.com:5432/app failed", "pa55-placeholder"},
		{KindURLUserinfo, `{"url":"redis://default:xxxxxxxx@cache.example.com:6379/0"}`,
			`{"url":"redis://default:<REDACTED:url_userinfo>@cache.example.com:6379/0"}`, "xxxxxxxx"},
		{KindDSNPassword, "open app:pa55-placeholder@tcp(db.example.com:3306)/app?parseTime=true",
			"open app:<REDACTED:dsn_password>@tcp(db.example.com:3306)/app?parseTime=true", "pa55-placeholder"},
		{KindDSNPassword, "conn: host=db.example.com port=5432 user=app password=pa55-placeholder dbname=app",
			"conn: host=db.example.com port=5432 user=app password=<REDACTED:dsn_password> dbname=app", "pa55-placeholder"},
		{KindDSNPassword, "Server=db.example.com;Database=app;User Id=app;Password=pa55-placeholder;",
			"Server=db.example.com;Database=app;User Id=app;Password=<REDACTED:dsn_password>;", "pa55-placeholder"},
		{KindAuthHeader, "request header Authorization: Bearer xxxxxxxxxxxxxxxx rejected",
			"request header Authorization: Bearer <REDACTED:auth_header> rejected", "xxxxxxxxxxxxxxxx"},
		{KindAuthHeader, `{"headers":{"authorization":"Basic eHh4Onh4eA=="}}`,
			`{"headers":{"authorization":"Basic <REDACTED:auth_header>"}}`, "eHh4Onh4eA=="},
		{KindPrivateKey, "key:\n" + pemBlock("PRIVATE KEY", "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx") + "\nend",
			"key:\n<REDACTED:private_key>\nend", "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"},
		{KindPrivateKey, `{"body":"` + strings.ReplaceAll(pemBlock("RSA PRIVATE KEY", "xxxxxxxx\nyyyyyyyy"), "\n", `\n`) + `"}`,
			`{"body":"<REDACTED:private_key>"}`, "yyyyyyyy"},
		// 截断的私钥（没有 END 行）：BEGIN 之后的那一段整个换掉
		{KindPrivateKey, "log tail: " + "-----BEGIN EC PRIVATE KEY-----\nxxxxxxxxxxxxxxxx",
			"log tail: <REDACTED:private_key>", "xxxxxxxxxxxxxxxx"},
		{KindJWT, "token=" + fakeJWT(`{"sub":"example"}`) + " expired",
			"token=<REDACTED:jwt> expired", fakeJWT(`{"sub":"example"}`)},
		{KindJWT, `{"id_token":"` + fakeJWT(`{"sub":"example","aud":"example.com"}`) + `"}`,
			`{"id_token":"<REDACTED:jwt>"}`, fakeJWT(`{"sub":"example","aud":"example.com"}`)},
		{KindVendorToken, "aws_access_key_id = AKIAIOSFODNN7EXAMPLE",
			"aws_access_key_id = <REDACTED:vendor_token>", "AKIAIOSFODNN7EXAMPLE"},
		{KindVendorToken, "GITHUB_TOKEN=ghp_" + strings.Repeat("x", 36),
			"GITHUB_TOKEN=<REDACTED:vendor_token>", "ghp_" + strings.Repeat("x", 36)},
		{KindVendorToken, "pat github_pat_" + strings.Repeat("x", 22) + "_" + strings.Repeat("y", 30),
			"pat <REDACTED:vendor_token>", strings.Repeat("y", 30)},
		{KindVendorToken, "slack xoxb-" + strings.Repeat("0", 10) + "-" + strings.Repeat("x", 12),
			"slack <REDACTED:vendor_token>", strings.Repeat("x", 12)},
		{KindVendorToken, "key sk-ant-" + strings.Repeat("x", 32),
			"key <REDACTED:vendor_token>", "sk-ant-" + strings.Repeat("x", 32)},
		{KindVendorToken, "mcp token atlp_" + strings.Repeat("x", 43),
			"mcp token <REDACTED:vendor_token>", "atlp_" + strings.Repeat("x", 43)},
	}
	for _, c := range cases {
		got, counts := Text(c.in)
		if c.want != "" && got != c.want {
			t.Errorf("%s：\n 原文 %q\n 得到 %q\n 应为 %q", c.kind, c.in, got, c.want)
		}
		if strings.Contains(got, c.secret) {
			t.Errorf("%s：原值还在：%q", c.kind, got)
		}
		if !strings.Contains(got, PlaceholderPrefix+string(c.kind)+">") {
			t.Errorf("%s：没有带类别的占位：%q", c.kind, got)
		}
		if len(counts) != 1 || counts[0].Kind != c.kind || counts[0].Count != 1 {
			t.Errorf("%s：计数 %+v，应为一类一处", c.kind, counts)
		}
	}
}

// 本系统自己签发的两种令牌（现生成、从没用过的随机值）：按真实的开头认得出（前缀改了这里先红）
func TestTextReplacesOwnTokens(t *testing.T) {
	api, err := apitoken.Generate()
	if err != nil {
		t.Fatal(err)
	}
	cluster, err := clustertoken.Generate()
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{api.Plaintext, cluster.Plaintext} {
		got, counts := Text("Authorization header missing; token " + tok + " in env")
		if strings.Contains(got, tok) || len(counts) != 1 || counts[0].Kind != KindVendorToken {
			t.Errorf("令牌 %s… 没被换掉：%q %+v", tok[:8], got, counts)
		}
	}
}

// 反例：链路编号、提交哈希、UUID、普通长串、对象名、不带账号密码的地址、只作变量名的 password —— 必须原样（被换掉模型就没法按编号继续查）
func TestTextLeavesNonCredentialsAlone(t *testing.T) {
	samples := []string{
		"traceId 4bf92f3577b34da6a3ce929d0e0e4736 spanId 00f067aa0ba902b7",
		"commit 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 deployed",
		"short sha ff678b6d, merge 38be672a5e31c611f68ec6dc52b1d80e234f1502",
		"incident 00000000-0000-0000-0000-000000000001 / request 123e4567-e89b-12d3-a456-426614174000",
		"payload " + strings.Repeat("Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7", 4),
		"base64 aGVsbG8gd29ybGQgdGhpcyBpcyBub3QgYSBzZWNyZXQgYXQgYWxs",
		"pod shop/checkout-7d9f8b6c5-abcde in deployment checkout-7d9f8b6c5",
		"GET https://api.example.com:8443/v1/orders?id=42 returned 503",
		"git@github.com:example/repo.git",
		"mailto:ops@example.com",
		"invalid password: password must be at least 8 characters",
		"password= (empty) for user app",
		"func validatePassword(password string) error",
		`{"password":"","user":"app"}`,
		"Authorization header missing",
		"Bearer realm=\"example\"",
		"AKIA is the prefix of an access key id",
		"-----BEGIN CERTIFICATE-----\nxxxx\n-----END CERTIFICATE-----",
		"-----BEGIN PUBLIC KEY-----\nxxxx\n-----END PUBLIC KEY-----",
		"eyJhbGciOi is how a JWT header starts",
		"sk-proj placeholder and sk-ant without body",
		"atlp_ is the access token prefix",
		"host=db.example.com port=5432 dbname=app",
		"<REDACTED:url_userinfo> already replaced",
	}
	for _, s := range samples {
		got, counts := Text(s)
		if got != s || len(counts) != 0 {
			t.Errorf("误伤：\n 原文 %q\n 得到 %q %+v", s, got, counts)
		}
	}
}

// 已经换过的再过一遍不变、计数为 0（底座与再收窄都可能过两遍）
func TestTextIdempotent(t *testing.T) {
	in := "postgres://app:pa55-placeholder@db.example.com/app AKIAIOSFODNN7EXAMPLE Authorization: Bearer xxxxxxxxxxxx"
	once, c1 := Text(in)
	twice, c2 := Text(once)
	if once != twice || len(c2) != 0 {
		t.Errorf("第二遍变了：%q → %q %+v", once, twice, c2)
	}
	if total(c1) != 3 {
		t.Errorf("第一遍应三处：%+v", c1)
	}
}

// 一段里多类、多处：按类别合计，类别顺序固定（审计、指标逐字稳定）
func TestTextCountsByKind(t *testing.T) {
	in := "a AKIAIOSFODNN7EXAMPLE b ASIAIOSFODNN7EXAMPLE c redis://u:xxxxxxxx@h.example.com d"
	_, counts := Text(in)
	want := []Count{{Kind: KindURLUserinfo, Count: 1}, {Kind: KindVendorToken, Count: 2}}
	if len(counts) != len(want) {
		t.Fatalf("计数 %+v，应为 %+v", counts, want)
	}
	for i := range want {
		if counts[i] != want[i] {
			t.Errorf("第 %d 类：%+v，应为 %+v", i, counts[i], want[i])
		}
	}
}

func TestKindsListed(t *testing.T) {
	seen := map[Kind]bool{}
	for _, r := range rules {
		seen[r.kind] = true
	}
	for _, k := range Kinds() {
		if !seen[k] {
			t.Errorf("类别 %s 没有规则", k)
		}
		delete(seen, k)
	}
	for k := range seen {
		t.Errorf("规则里的类别 %s 不在 Kinds()", k)
	}
}

func total(cs []Count) int {
	n := 0
	for _, c := range cs {
		n += c.Count
	}
	return n
}

// 包的形状保证「替换不是判断」：导出的函数没有一个返回 bool（有人加「命中就拒」的入口，这里先红）
func TestScrubExportsNoPredicate(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() || fn.Type.Results == nil {
				continue
			}
			checked++
			for _, r := range fn.Type.Results.List {
				if id, ok := r.Type.(*ast.Ident); ok && id.Name == "bool" {
					t.Errorf("%s 导出了返回 bool 的函数 %s：兜底只替换、只计数，⛔ 不给别处据此分支", name, fn.Name.Name)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("一个导出函数也没扫到：扫描装置没起作用")
	}
}

// 阳性对照：扫描装置认得出返回 bool 的导出函数
func TestScrubExportsNoPredicate_DetectsBool(t *testing.T) {
	src := "package x\nfunc Looks(s string) bool { return true }\n"
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	fn := f.Decls[0].(*ast.FuncDecl)
	id, ok := fn.Type.Results.List[0].Type.(*ast.Ident)
	if !ok || id.Name != "bool" {
		t.Fatal("扫描方法认不出返回 bool 的函数")
	}
}

// 按类别数现有的占位；换过一遍的文本数出来与当时换了几处一样
func TestPlaceholders(t *testing.T) {
	out, counts := Text("postgres://app:S3cretValue@db/x mysql://app:S3cretValue@db/y authorization: bearer abcdefgh")
	if got := Placeholders(out); !slices.Equal(got, counts) || Total(got) != 3 {
		t.Errorf("数出 %+v，换了 %+v", got, counts)
	}
	if got := Placeholders("普通文本"); got != nil {
		t.Errorf("没有占位时应为 nil：%+v", got)
	}
}
