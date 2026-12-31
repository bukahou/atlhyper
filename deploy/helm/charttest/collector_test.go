package charttest

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
	"AtlHyper/atlhyper_station/collectorconfig"
	stationconfig "AtlHyper/atlhyper_station/config"
	"AtlHyper/model_v3/apm"
)

type component = map[string]any

// collectorConfig 采集器配置里要核对的部分
type collectorConfig struct {
	Receivers  map[string]component
	Processors map[string]component
	Exporters  map[string]component
	Extensions map[string]component
	Service    struct {
		Extensions []string
		Pipelines  map[string]struct{ Receivers, Processors, Exporters []string }
	}
	raw string
}

// collectorOf 拿安装包写给生成配置那个容器的环境变量，用真的程序代码读出来、生成一份。
// 变量名写错、少给一个、值的写法不对，都在这里失败
func collectorOf(t *testing.T, ms manifests) collectorConfig {
	t.Helper()
	return generated(t, ms, "station", "render-collector-config", stationconfig.LoadCollectorParams)
}

// generated 按一个容器的环境变量生成的采集器配置：Station 在 render-collector-config 里生成，每台节点上的由 agent 自己生成
func generated[P collectorconfig.Params](t *testing.T, ms manifests, component, container string, load func() (P, error)) collectorConfig {
	t.Helper()
	known := map[string]bool{}
	for _, entry := range os.Environ() {
		if key, _, _ := strings.Cut(entry, "="); strings.HasPrefix(key, "AGENT_") || strings.HasPrefix(key, "STATION_") || strings.HasPrefix(key, "POD_") || key == "NODE_NAME" || key == "NODE_IP" {
			known[key] = true
		}
	}
	params := loadWith(t, known, containerEnv(t, ms, component, container), load)
	raw, err := collectorconfig.Render(params)
	if err != nil {
		t.Fatalf("程序不肯按这份环境变量生成配置：%v", err)
	}
	var c collectorConfig
	if err := yaml.Unmarshal(raw, &c); err != nil {
		t.Fatalf("采集器的配置不是合法的 YAML：%v", err)
	}
	c.raw = string(raw)
	return c
}

// scrapeJob 按任务名取一段 Prometheus 抓取配置，在哪个接收器里都行；没有时为 nil
func (c collectorConfig) scrapeJob(name string) component {
	for id, receiver := range c.Receivers {
		if id != "prometheus" && !strings.HasPrefix(id, "prometheus/") {
			continue
		}
		config, _ := receiver["config"].(map[string]any)
		jobs, _ := config["scrape_configs"].([]any)
		for _, j := range jobs {
			if job := j.(map[string]any); job["job_name"] == name {
				return job
			}
		}
	}
	return nil
}

// 每一种装法都生成得出来；流水线用到的部件都声明了，声明了的都用上（采集器对没用上的只记一条日志，看不出写错了名字）
func TestCollector_PipelinesUseDeclaredComponents(t *testing.T) {
	for _, name := range []string{"full", "existing-secret", "external-clickhouse", "no-node-exporter", "exposed"} {
		t.Run(name, func(t *testing.T) {
			c := collectorOf(t, mustRender(t, variants(t)[name]))
			used := map[string]map[string]bool{"receivers": {}, "processors": {}, "exporters": {}, "extensions": {}}
			for _, e := range c.Service.Extensions {
				used["extensions"][e] = true
			}
			for pipeline, p := range c.Service.Pipelines {
				for section, names := range map[string][]string{"receivers": p.Receivers, "processors": p.Processors, "exporters": p.Exporters} {
					if len(names) == 0 {
						t.Errorf("流水线 %s 没有 %s", pipeline, section)
					}
					for _, n := range names {
						used[section][n] = true
					}
				}
				if p.Processors[0] != "memory_limiter" {
					t.Errorf("流水线 %s 的 memory_limiter 要排第一", pipeline)
				}
				// 攒批在写库的那一步做：batch 处理器之后没有连接、认不出是哪个 Pod 发来的，写不进去也不会告诉发送方
				if slices.ContainsFunc(p.Processors, func(s string) bool { return strings.HasPrefix(s, "batch") }) {
					t.Errorf("流水线 %s 不该有 batch 处理器", pipeline)
				}
			}
			for section, declared := range map[string]map[string]component{"receivers": c.Receivers, "processors": c.Processors, "exporters": c.Exporters, "extensions": c.Extensions} {
				for n := range declared {
					if !used[section][n] {
						t.Errorf("%s 里的 %s 没有用上", section, n)
					}
				}
				for n := range used[section] {
					if _, ok := declared[n]; !ok {
						t.Errorf("%s 用了没声明的 %s", section, n)
					}
				}
			}
		})
	}
}

// 安装包里写的设置一路到了生成的配置里：集群名、库名、保留多久、写到哪、抓不抓
func TestCollector_SettingsReachTheConfig(t *testing.T) {
	c := collectorOf(t, mustRender(t, render{cluster: newFakeCluster(t), set: []string{"station.retention=48h", "station.clickhouse.database=shop_data"}}))
	clickhouse := c.Exporters["clickhouse"]
	if clickhouse["ttl"] != "48h" || clickhouse["database"] != "shop_data" || !strings.HasPrefix(fmt.Sprint(clickhouse["endpoint"]), "tcp://127.0.0.1:9000") {
		t.Errorf("保留时长、库名或地址没有用设置的：%v", clickhouse)
	}
	if !strings.Contains(fmt.Sprint(c.Processors["resource"]), "key:cluster.name value:shop") {
		t.Errorf("没有标上集群名：%v", c.Processors["resource"])
	}

	job, _, _ := query.PacketDropScrape()
	const scrape = "station.collector.scrape."
	for name, tc := range map[string]struct {
		set                    []string
		ingress, cilium, drops bool
	}{
		"默认：入口认得出的都抓":         {nil, true, true, false},
		"老的写法，打开 Cilium":      {[]string{scrape + "ciliumEnvoy=true", scrape + "ciliumDrops=true"}, true, true, true},
		"老的写法，关掉 Cilium":      {[]string{scrape + "ciliumEnvoy=false"}, true, false, false},
		"写着 auto":             {[]string{scrape + "ciliumEnvoy=auto"}, true, true, false},
		"入口都不抓":               {[]string{scrape + "ingress=false", scrape + "ciliumEnvoy=true"}, false, false, false},
		"旧版的默认值整个顶替新版的，没有这一项": {[]string{scrape + "ingress=null"}, true, true, false},
	} {
		ms := mustRender(t, render{cluster: newFakeCluster(t), set: tc.set})
		c := collectorOf(t, ms)
		nginx, traefik := c.scrapeJob(query.IngressJobNginx) != nil, c.scrapeJob(query.IngressJobTraefik) != nil
		if cilium, drops := c.scrapeJob(query.IngressJobCilium) != nil, c.scrapeJob(job) != nil; nginx != tc.ingress || traefik != tc.ingress || cilium != tc.cilium || drops != tc.drops {
			t.Errorf("%s：抓 nginx、Traefik、Cilium、丢包 = %v %v %v %v，want %v %v %v %v", name, nginx, traefik, cilium, drops, tc.ingress, tc.ingress, tc.cilium, tc.drops)
		}
		// Station 自己知道的与配置里的是同一份
		render, own := containerEnv(t, ms, "station", "render-collector-config"), containerEnv(t, ms, "station", "station")
		for _, key := range []string{"STATION_SCRAPE_INGRESS", "STATION_SCRAPE_CILIUM_ENVOY", "STATION_SCRAPE_CILIUM_DROPS"} {
			if render[key] == "" || render[key] != own[key] {
				t.Errorf("%s：%s 生成配置的是 %q，Station 的是 %q", name, key, render[key], own[key])
			}
		}
	}
}

// 中间件自己的状态默认就收，旧版的默认值里没有这一项时也收；关掉时采集器不收，Station 也知道关着（只认、不连）
func TestCollector_Middleware(t *testing.T) {
	const key, receiver = "STATION_SCRAPE_MIDDLEWARE", "receiver_creator/middleware"
	const value = "station.collector.scrape.middleware="
	for name, tc := range map[string]struct {
		set  []string
		want string
	}{
		"默认":     {nil, "true"},
		"没有这一项":  {[]string{value + "null"}, "true"},
		"关掉":     {[]string{value + "false"}, "false"},
		"写明要收":   {[]string{value + "true"}, "true"},
		"其余的都关着": {[]string{"station.collector.scrape.ingress=false"}, "true"},
	} {
		ms := mustRender(t, render{cluster: newFakeCluster(t), set: tc.set})
		if _, collected := collectorOf(t, ms).Receivers[receiver]; collected != (tc.want == "true") {
			t.Errorf("%s：采集器收不收 = %v", name, collected)
		}
		for _, container := range []string{"render-collector-config", "station"} {
			if got := containerEnv(t, ms, "station", container)[key]; got != tc.want {
				t.Errorf("%s：%s 的 %s = %q，要 %q", name, container, key, got, tc.want)
			}
		}
	}
}

// 采集器自己限的内存跟着容器的上限走，改了上限不用再改第二处；没有上限时用默认上限算出来的
func TestCollector_MemoryFollowsLimit(t *testing.T) {
	for _, tc := range []struct {
		name, set    string
		limit, spike float64
	}{
		{"默认（3Gi）", "", 2150, 460},
		{"改成 1Gi", "station.collector.resources.limits.memory=1Gi", 716, 153},
		{"十进制单位", "station.collector.resources.limits.memory=2000M", 1335, 286},
		{"只写字节数", "station.collector.resources.limits.memory=1073741824", 716, 153},
		{"去掉上限", "station.collector.resources.limits.memory=null", 2150, 460},
		{"整个去掉", "station.collector.resources=null", 2150, 460},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := render{set: []string{"secrets.existingSecret=own"}}
			if tc.set != "" {
				r.set = append(r.set, tc.set)
			}
			limiter := collectorOf(t, mustRender(t, r)).Processors["memory_limiter"]
			if limiter["limit_mib"] != tc.limit || limiter["spike_limit_mib"] != tc.spike {
				t.Errorf("限 %v、突增留 %v，want %v、%v", limiter["limit_mib"], limiter["spike_limit_mib"], tc.limit, tc.spike)
			}
		})
	}
}

// 外接 ClickHouse 的密码只在 Secret 里：生成配置的容器拿不到、清单里也看不到；采集器启动时从环境变量读。
// 账号与地址写进配置
func TestCollector_PasswordStaysInSecret(t *testing.T) {
	ms := mustRender(t, variants(t)["external-clickhouse"])
	clickhouse := collectorOf(t, ms).Exporters["clickhouse"]
	if clickhouse["username"] != "shop" || clickhouse["password"] != "${env:CLICKHOUSE_PASSWORD}" || !strings.HasPrefix(fmt.Sprint(clickhouse["endpoint"]), "tcp://clickhouse.example.com:9000") {
		t.Errorf("账号、密码的取法或地址不对：%v", clickhouse)
	}
	for _, m := range ms {
		if m.kind != "Secret" && strings.Contains(m.text, "placeholder1") {
			t.Errorf("%s/%s 里写着密码", m.kind, m.name)
		}
	}
	for container, want := range map[string]string{"render-collector-config": "", "collector": "placeholder1", "station": "placeholder1"} {
		if got := containerEnv(t, ms, "station", container)[clickhousePasswordKey]; got != want {
			t.Errorf("%s 拿到的密码是 %q，want %q", container, got, want)
		}
	}
}

var quoted = regexp.MustCompile(`metric\.name != "([^"]+)"`)

// 入口指标：换成的名字正是 Agent 查的那几个
func TestCollector_IngressNamesMatchAgent(t *testing.T) {
	c := collectorOf(t, mustRender(t, render{cluster: newFakeCluster(t)}))
	normalize := fmt.Sprint(c.Processors["transform/ingress_normalize"])
	for _, name := range []string{query.MetricIngressRequests, query.MetricIngressDuration, query.MetricIngressTimeouts, query.MetricIngressSeen} {
		if !strings.Contains(normalize, `set(name, "`+name+`")`) {
			t.Errorf("归一化里没有 %s", name)
		}
	}
	if !slices.Contains(c.Service.Pipelines["metrics/ingress"].Processors, "transform/ingress_normalize") {
		t.Errorf("没有接进流水线：%v", c.Service.Pipelines["metrics/ingress"])
	}
}

// 应用的链路、日志、指标带上 Agent 认工作负载要的属性
func TestCollector_ResourceAttributesForAgent(t *testing.T) {
	c := collectorOf(t, mustRender(t, render{cluster: newFakeCluster(t)}))
	metadata := fmt.Sprint(c.Processors["k8sattributes"]["extract"])
	for _, attr := range []apm.ResourceAttr{apm.ResAttrK8sNamespace, apm.ResAttrK8sPod, apm.ResAttrK8sNode, apm.ResAttrK8sDeployment, apm.ResAttrK8sStatefulSet, apm.ResAttrK8sDaemonSet, apm.ResAttrContainerImageTag} {
		if !regexp.MustCompile(`[ \[]` + regexp.QuoteMeta(attr.Name) + `[ \]]`).MatchString(metadata) {
			t.Errorf("k8sattributes 没有取 %s", attr.Name)
		}
	}
	for _, signal := range []string{"traces", "logs", "metrics"} {
		if !slices.Contains(c.Service.Pipelines[signal].Processors, "k8sattributes") {
			t.Errorf("%s 没有经过 k8sattributes", signal)
		}
	}
}

// 丢包：打开后任务名、指标名、节点标签与 Agent 查的一致，没有别的抓取任务时也接得上流水线
func TestCollector_PacketDropsMatchAgent(t *testing.T) {
	job, metric, nodeLabel := query.PacketDropScrape()
	c := collectorOf(t, mustRender(t, render{cluster: newFakeCluster(t), set: []string{"station.collector.scrape.ciliumDrops=true"}}))
	scrape := c.scrapeJob(job)
	if scrape == nil {
		t.Fatalf("没有任务 %s", job)
	}
	if !slices.Contains(c.Service.Pipelines["metrics"].Receivers, "prometheus") {
		t.Errorf("没有接进指标的流水线：%v", c.Service.Pipelines["metrics"].Receivers)
	}
	if rules := fmt.Sprint(scrape["metric_relabel_configs"]); !strings.Contains(rules, "action:keep regex:"+metric+" ") {
		t.Errorf("只留 %s：%s", metric, rules)
	}
	if rules := fmt.Sprint(scrape["relabel_configs"]); !strings.Contains(rules, "source_labels:[__meta_kubernetes_pod_node_name] target_label:"+nodeLabel) {
		t.Errorf("要带上节点名：%s", rules)
	}
}
