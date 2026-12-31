package embedded

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/confmap/xconfmap"
	"sigs.k8s.io/yaml"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/common/embeddedcollector"
	"AtlHyper/model_v3/middleware"
)

// podToken 配置里写着的令牌在哪，这台机器上没有
const podToken = "/var/run/secrets/kubernetes.io/serviceaccount/token"

func everything() collectorconfig.StationParams {
	accounts, _ := middleware.ParseAccounts(map[string]string{
		"postgresql.shop.db.username": "atlhyper", "postgresql.shop.db.password": "placeholder",
		"mysql.shop.db.username": "atlhyper", "mysql.shop.db.password": "placeholder", "redis.shop.cache.password": "placeholder",
	})
	return collectorconfig.StationParams{
		ClusterName: "cluster-1", InMemory: true,
		ClickHouse: collectorconfig.ClickHouseParams{Address: "192.0.2.10:9000", Database: "atlhyper", Retention: 168 * time.Hour, Username: "writer", Password: "place$holder"},
		Scrape:     collectorconfig.ScrapeParams{Kubelet: true, Ingress: true, CiliumEnvoy: true, CiliumDrops: true, Middleware: true},
		Memory:     collectorconfig.MemoryParams{LimitMiB: 700, SpikeLimitMiB: 150},
		Queue:      collectorconfig.QueueParams{Size: 200, Consumers: 4},
		Accounts:   collectorconfig.MiddlewareAccounts{List: accounts},
	}
}

// 生成的配置里用到的部件都编进来了，每一项设置都认得，编进来的也都用得到
func TestComponents_KnowEveryGeneratedConfig(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "192.0.2.1") // 几个部件一建就要知道 K8s 的接口在哪，不连
	t.Setenv("KUBERNETES_SERVICE_PORT", "443")
	least := everything()
	least.Scrape, least.Accounts, least.ClickHouse.Username, least.ClickHouse.Password = collectorconfig.ScrapeParams{}, collectorconfig.MiddlewareAccounts{}, "", ""
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for name, p := range map[string]collectorconfig.Params{"都开着": everything(), "都关着": least, "只管中间件的": collectorconfig.MiddlewareParams{StationParams: everything()}} {
		content, err := collectorconfig.Render(p)
		if err != nil {
			t.Fatal(err)
		}
		content = bytes.ReplaceAll(content, []byte(podToken), []byte(token)) // 核对设置时就要那个文件在
		if err := Program.Check(t.Context(), content); err != nil {
			t.Errorf("%s，核对设置：%v", name, err)
		}
		// 再真的建一遍各条管道。换成不登录：Pod 里的令牌与证书这里没有
		collector, err := Program.NewCollector(bytes.ReplaceAll(content, []byte("auth_type: serviceAccount"), []byte("auth_type: none")), embeddedcollector.StopOnSignals)
		if err != nil {
			t.Fatal(err)
		}
		if err := collector.DryRun(t.Context()); err != nil {
			t.Errorf("%s，建管道：%v", name, err)
		}
		for _, id := range regexp.MustCompile(`(?m)^  ([a-z0-9_]+)(/[a-z_-]+)?:`).FindAllStringSubmatch(string(content), -1) {
			used[id[1]] = true
		}
		checkTemplates(t, content, used)
	}
	factories, err := Components()
	if err != nil {
		t.Fatal(err)
	}
	current, old := map[string]bool{}, map[string]bool{}
	sortNames(factories.Receivers, current, old)
	sortNames(factories.Processors, current, old)
	sortNames(factories.Exporters, current, old)
	sortNames(factories.Extensions, current, old)
	for kind := range current {
		if !used[kind] {
			t.Errorf("编进来的 %s 哪一种配置都用不到", kind)
		}
	}
	for kind := range old {
		if used[kind] {
			t.Errorf("%s 是要去掉的旧名字，每次起来都有一行警告", kind)
		}
	}
}

// sortNames 有的部件登记了两个名字：它自己说的那个是现在的，另一个是还认得的旧名字
func sortNames[F component.Factory](factories map[component.Type]F, current, old map[string]bool) {
	for kind, factory := range factories {
		if kind == factory.Type() {
			current[kind.String()] = true
		} else {
			old[kind.String()] = true
		}
	}
}

var expression = regexp.MustCompile("`[^`]*`")

// checkTemplates receiver_creator 里的几种要等发现了才建，核对整份配置时不看它们：编没编进来、设置认不认得在这里看
func checkTemplates(t *testing.T, content []byte, used map[string]bool) {
	t.Helper()
	var tree struct {
		Receivers map[string]struct {
			Receivers map[string]struct{ Config map[string]any }
		}
	}
	if err := yaml.Unmarshal(expression.ReplaceAll(content, []byte("192.0.2.2:80")), &tree); err != nil {
		t.Fatal(err)
	}
	factories, err := Components()
	if err != nil {
		t.Fatal(err)
	}
	for creator, templates := range tree.Receivers {
		for name, template := range templates.Receivers {
			kind, _, _ := strings.Cut(name, "/")
			used[kind] = true
			factory := factories.Receivers[component.MustNewType(kind)]
			if factory == nil {
				t.Errorf("%s 要的 %s 没有编进来", creator, name)
				continue
			}
			cfg := factory.CreateDefaultConfig()
			if err := confmap.NewFromStringMap(template.Config).Unmarshal(cfg); err != nil {
				t.Errorf("%s 的设置认不得：%v", name, err)
			} else if err := xconfmap.Validate(cfg); err != nil {
				t.Errorf("%s 的设置不对：%v", name, err)
			}
		}
	}
}
