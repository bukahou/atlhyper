package collectorconfig

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.opentelemetry.io/collector/confmap"

	"AtlHyper/model_v3/middleware"
)

// oddPasswords 用户已经有的密码什么样都可能
var oddPasswords = []string{"000123", "true", "1e5", "null", "a$b", "a$$b$", "${env:HOME}", "a${b}c$${d}", `a\b\\`, "a`b`", `#x: "y'`, "[1,2]", "{a: b}", "密码 中间有空格", `末尾\`, `\`, `1234`}

// asCollectorReads 像采集器那样读：展开 ${file:…}（采集器自己的读法）
func asCollectorReads(t *testing.T, rendered []byte) *confmap.Conf {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "collector.yaml")
	if err := os.WriteFile(path, rendered, 0o600); err != nil {
		t.Fatal(err)
	}
	resolver, err := confmap.NewResolver(confmap.ResolverSettings{URIs: []string{"file:" + path}, ProviderFactories: []confmap.ProviderFactory{
		confmap.NewProviderFactory(func(confmap.ProviderSettings) confmap.Provider { return fromDisk{} }),
		confmap.NewProviderFactory(func(confmap.ProviderSettings) confmap.Provider { return fromNowhere{} }),
	}})
	if err != nil {
		t.Fatal(err)
	}
	conf, err := resolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("采集器读不进去：%v", err)
	}
	return conf
}

type fromDisk struct{}

func (fromDisk) Retrieve(_ context.Context, uri string, _ confmap.WatcherFunc) (*confmap.Retrieved, error) {
	content, err := os.ReadFile(strings.TrimPrefix(uri, "file:"))
	if err != nil {
		return nil, err
	}
	return confmap.NewRetrievedFromYAML(content)
}
func (fromDisk) Scheme() string                 { return "file" }
func (fromDisk) Shutdown(context.Context) error { return nil }

// fromNowhere 密码里写着 ${env:…} 的不该真的去读
type fromNowhere struct{}

func (fromNowhere) Retrieve(context.Context, string, confmap.WatcherFunc) (*confmap.Retrieved, error) {
	return confmap.NewRetrievedFromYAML([]byte("展开了"))
}
func (fromNowhere) Scheme() string                 { return "env" }
func (fromNowhere) Shutdown(context.Context) error { return nil }

var decoded = regexp.MustCompile(`^fromBase64\("([^"]*)"\)$`)

// evaluated receiver_creator 怎么展开一个值（照 receivercreator v0.151.0 的 config_expansion.go）：反引号里的是表达式，
// 反斜杠只有后面跟着反引号时才是转义，末尾带一个反斜杠的当成写错了。认得的表达式只有解 base64 这一种
func evaluated(t *testing.T, value string) string {
	t.Helper()
	var out strings.Builder
	start := -1
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case c == '\\' && i+1 == len(value):
			t.Fatalf("末尾带反斜杠，展开不了：%q", value)
		case c == '\\' && value[i+1] == '`':
			out.WriteByte('`')
			i++
		case c == '`' && start < 0:
			start = i + 1
		case c == '`':
			match := decoded.FindStringSubmatch(value[start:i])
			if match == nil {
				t.Fatalf("不认得的表达式 %q", value[start:i])
			}
			text, err := base64.StdEncoding.DecodeString(match[1])
			if err != nil {
				t.Fatal(err)
			}
			out.Write(text)
			start = -1
		case start < 0:
			out.WriteByte(c)
		}
	}
	if start >= 0 {
		t.Fatalf("反引号没有配成对：%q", value)
	}
	return out.String()
}

// 配置写成文件时密码从另抄的文件读，留在内存里时就写在配置里：到了接收器那里都与用户写的一样
func TestMiddlewareAccounts_ArriveAsWritten(t *testing.T) {
	for _, inMemory := range []bool{false, true} {
		t.Run(map[bool]string{false: "写成文件", true: "留在内存里"}[inMemory], func(t *testing.T) { testAccountsArrive(t, inMemory) })
	}
}

func testAccountsArrive(t *testing.T, inMemory bool) {
	for _, password := range oddPasswords {
		accounts, _ := middleware.ParseAccounts(map[string]string{
			"postgresql.shop.db.username": "atlhyper", "postgresql.shop.db.password": password,
			"redis.shop.cache.password": password, "mysql.shop.bad.password": password,
		})
		dir := t.TempDir()
		for name, content := range AccountFiles(accounts) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		p := sampleParams()
		p.Scrape.Middleware = true
		if p.InMemory, p.Accounts.List = inMemory, accounts; !inMemory {
			p.Accounts.Dir = dir
		}
		var params Params = p
		if inMemory {
			params = MiddlewareParams{p}
		}
		rendered, err := Render(params)
		if err != nil {
			t.Fatal(err)
		}
		if len(password) > 5 && strings.Contains(string(rendered), password) {
			t.Errorf("生成的配置里有密码 %q", password)
		}
		receivers := section(t, asCollectorReads(t, rendered), "receivers::receiver_creator/middleware::receivers").ToStringMap()
		if receivers["mysql/shop.bad"] != nil {
			t.Error("没有写用户名的也收")
		}
		for name, user := range map[string]any{"postgresql/shop.db": "atlhyper", "redis/shop.cache": nil} {
			template, _ := receivers[name].(map[string]any)
			config, _ := template["config"].(map[string]any)
			got, isText := config["password"].(string)
			if !isText || evaluated(t, got) != password {
				t.Errorf("%s 的密码 %q 到采集器那里成了 %#v", name, password, config["password"])
			}
			if text, _ := config["username"].(string); user != nil && evaluated(t, text) != user || user == nil && config["username"] != nil {
				t.Errorf("%s 的用户名是 %#v", name, config["username"])
			}
		}
	}
}
