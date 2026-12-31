package collectorconfig

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.opentelemetry.io/collector/confmap"

	"AtlHyper/model_v3/middleware"
)

// oddPasswords 用户已经有的密码什么样都可能
var oddPasswords = []string{"000123", "true", "1e5", "null", "a$b", "a$$b$", "${env:HOME}", "a${b}c$${d}", `a\b\\`, "a`b`", `#x: "y'`, "[1,2]", "{a: b}", "密码 中间有空格"}

// asCollectorReads 像采集器那样读：展开 ${file:…}（采集器自己的读法），再照 receiver_creator 展开反引号与反斜杠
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

// unquoted receiver_creator 展开一个值：反引号里的是表达式（这里只有空字符串与地址），反斜杠后面的那一个字符原样
func unquoted(value string) string {
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
			out.WriteByte(value[i])
		case '`':
			end := i + 1 + strings.IndexByte(value[i+1:], '`')
			if expression := value[i+1 : end]; expression != `""` {
				out.WriteString("<" + expression + ">")
			}
			i = end
		default:
			out.WriteByte(value[i])
		}
	}
	return out.String()
}

func TestMiddlewareAccounts_ArriveAsWritten(t *testing.T) {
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
		p.Accounts = MiddlewareAccounts{Dir: dir, List: accounts}
		rendered, err := Render(p)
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
			if !isText || unquoted(got) != password {
				t.Errorf("%s 的密码 %q 到采集器那里成了 %#v", name, password, config["password"])
			}
			if text, _ := config["username"].(string); user != nil && unquoted(text) != user || user == nil && config["username"] != nil {
				t.Errorf("%s 的用户名是 %#v", name, config["username"])
			}
		}
	}
}
