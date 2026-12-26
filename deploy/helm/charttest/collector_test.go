package charttest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/yaml"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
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

func collectorOf(t *testing.T, ms manifests) collectorConfig {
	t.Helper()
	raw := get[*corev1.ConfigMap](t, ms, "ConfigMap", releaseName+"-otel-collector").Data["config.yaml"]
	var c collectorConfig
	if err := yaml.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("采集器的配置不是合法的 YAML：%v", err)
	}
	c.raw = raw
	return c
}

// scrapeJob 按任务名取一段 Prometheus 抓取配置；没有时为 nil
func (c collectorConfig) scrapeJob(name string) component {
	config, _ := c.Receivers["prometheus"]["config"].(map[string]any)
	jobs, _ := config["scrape_configs"].([]any)
	for _, job := range jobs {
		if j, ok := job.(map[string]any); ok && j["job_name"] == name {
			return j
		}
	}
	return nil
}

// 流水线用到的部件都声明了，声明了的都用上（采集器对没用上的只记一条日志，看不出写错了名字）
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
				// 按连接认 Pod 的要在攒批之前：攒完批连接就没有了
				if at, batch := slices.Index(p.Processors, "k8sattributes"), slices.IndexFunc(p.Processors, func(s string) bool { return strings.HasPrefix(s, "batch") }); at > batch {
					t.Errorf("流水线 %s 的 k8sattributes 要在 batch 之前", pipeline)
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

// 节点指标：白名单与 Agent 查的一致，任务名与归一化用的服务名一致，去自己装的（或指定的）那个 Service 找
func TestCollector_NodeExporterMatchesAgent(t *testing.T) {
	for name, want := range map[string]struct{ namespace, service string }{
		"full":    {releaseNS, releaseName + "-node-exporter"},
		"exposed": {"monitoring", "node-exporter"},
	} {
		c := collectorOf(t, mustRender(t, variants(t)[name]))
		job := c.scrapeJob("node-exporter")
		if job == nil {
			t.Fatalf("%s：没有 node-exporter 的抓取任务", name)
		}
		var keep []string
		for _, rule := range job["metric_relabel_configs"].([]any) {
			if r := rule.(map[string]any); r["action"] == "keep" {
				keep = append(keep, r["regex"].(string))
			}
		}
		if !slices.Equal(keep, []string{query.NodeExporterKeepRegex()}) {
			t.Errorf("%s：白名单与 NodeExporterKeepRegex() 不一致。重新生成：%s", name, query.NodeExporterKeepRegex())
		}
		discovery := fmt.Sprint(job["kubernetes_sd_configs"], job["relabel_configs"])
		if !strings.Contains(discovery, "names:["+want.namespace+"]") || !strings.Contains(discovery, "regex:"+want.service+" ") {
			t.Errorf("%s：应当去 %s/%s 找：%s", name, want.namespace, want.service, discovery)
		}
		if !strings.Contains(c.raw, `set(attributes["net.host.name"], attributes["server.address"]) where attributes["service.name"] == "node-exporter"`) {
			t.Errorf("%s：Agent 按 net.host.name 认节点，这一条不能少", name)
		}
	}
	if c := collectorOf(t, mustRender(t, variants(t)["no-node-exporter"])); c.scrapeJob("node-exporter") != nil {
		t.Error("没有 node-exporter 时不该有抓取任务")
	}
}

var quoted = regexp.MustCompile(`metric\.name != "([^"]+)"`)

// kubelet 指标：留下的正好是 Agent 查的
func TestCollector_KubeletMetricsMatchAgent(t *testing.T) {
	c := collectorOf(t, mustRender(t, render{cluster: newFakeCluster(t)}))
	conditions := c.Processors["filter/kubeletstats"]["metric_conditions"].([]any)
	var kept []string
	for _, m := range quoted.FindAllStringSubmatch(conditions[0].(string), -1) {
		kept = append(kept, m[1])
	}
	want := slices.Clone(query.KubeletStatsMetrics)
	slices.Sort(kept)
	slices.Sort(want)
	if !slices.Equal(kept, want) {
		t.Errorf("留下的是 %v，Agent 查的是 %v", kept, want)
	}
}

// 入口指标：归一化之后的名字正是 Agent 查的（从 Agent 的源码里取，那边是包内常量）
func TestCollector_IngressNamesMatchAgent(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(repoRoot, "atlhyper_agent_v2/repository/ch/query/slo_ingress_query.go"))
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`metricIngress\w+\s*=\s*"(ingress_\w+)"`).FindAllStringSubmatch(string(source), -1)
	if len(names) < 2 {
		t.Fatalf("没有从 Agent 的源码里认出入口指标的名字：%v", names)
	}
	c := collectorOf(t, mustRender(t, variants(t)["exposed"]))
	for _, name := range names {
		if !strings.Contains(c.raw, `set(name, "`+name[1]+`")`) {
			t.Errorf("归一化里没有 %s", name[1])
		}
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
	if !strings.Contains(fmt.Sprint(c.Processors["resource"]), apm.ResAttrK8sCluster.Name) {
		t.Errorf("没有标上 %s", apm.ResAttrK8sCluster.Name)
	}
}

func rulesOf(job component, section, action string) (rules []map[string]any) {
	list, _ := job[section].([]any)
	for _, rule := range list {
		if r := rule.(map[string]any); r["action"] == action {
			rules = append(rules, r)
		}
	}
	return rules
}

// 没在用的 nbd 设备不收（内核模块一加载就是 16 个）；别的盘不受影响。要排在白名单前面，两条都是整串匹配
func TestCollector_IdleNbdDevicesDropped(t *testing.T) {
	job := collectorOf(t, mustRender(t, variants(t)["full"])).scrapeJob("node-exporter")
	dropped := func(series string) bool {
		for _, r := range rulesOf(job, "metric_relabel_configs", "drop") {
			if fmt.Sprint(r["source_labels"]) == "[__name__ device]" && regexp.MustCompile("^(?:"+r["regex"].(string)+")$").MatchString(series) {
				return true
			}
		}
		return false
	}
	for series, want := range map[string]bool{
		"node_disk_written_bytes_total;nbd0": true, "node_disk_flush_requests_total;nbd15": true, "node_disk_written_bytes_total;sda": false,
		"node_disk_flush_requests_total;nvme0n1": false, "node_network_receive_bytes_total;eth0": false, "node_filesystem_size_bytes;/dev/nbd0": false,
	} {
		if dropped(series) != want {
			t.Errorf("%s 丢弃 = %v，应为 %v", series, !want, want)
		}
	}
	if rules := job["metric_relabel_configs"].([]any); rules[len(rules)-1].(map[string]any)["action"] != "keep" {
		t.Error("白名单要排在最后")
	}
}

// 丢包：默认不抓；打开后任务名、指标名、节点标签与 Agent 查的一致，只抓 cilium 代理声明的那个端口。没有别的抓取任务时也接得上流水线
func TestCollector_PacketDropsMatchAgent(t *testing.T) {
	job, metric, nodeLabel := query.PacketDropScrape()
	if c := collectorOf(t, mustRender(t, variants(t)["full"])); c.scrapeJob(job) != nil {
		t.Error("默认不该抓丢包")
	}
	c := collectorOf(t, mustRender(t, render{cluster: newFakeCluster(t), set: []string{"station.collector.scrape.ciliumDrops=true", "agent.nodeExporter.enabled=false"}}))
	scrape := c.scrapeJob(job)
	if scrape == nil {
		t.Fatalf("没有任务 %s", job)
	}
	if !slices.Contains(c.Service.Pipelines["metrics"].Receivers, "prometheus") {
		t.Errorf("没有接进指标的流水线：%v", c.Service.Pipelines["metrics"].Receivers)
	}
	if keep := rulesOf(scrape, "metric_relabel_configs", "keep"); len(keep) != 1 || keep[0]["regex"] != metric {
		t.Errorf("只留 %s：%v", metric, keep)
	}
	if keep := rulesOf(scrape, "relabel_configs", "keep"); len(keep) != 1 || keep[0]["regex"] != "cilium;hubble-metrics" ||
		fmt.Sprint(keep[0]["source_labels"]) != "[__meta_kubernetes_pod_label_k8s_app __meta_kubernetes_pod_container_port_name]" {
		t.Errorf("找的是 cilium 代理的 hubble-metrics 端口：%v", keep)
	}
	if rules := fmt.Sprint(scrape["relabel_configs"]); !strings.Contains(rules, "source_labels:[__meta_kubernetes_pod_node_name] target_label:"+nodeLabel) {
		t.Errorf("要带上节点名：%s", rules)
	}
	if scrape["scrape_interval"] != "60s" {
		t.Errorf("一分钟一次就够：%v", scrape["scrape_interval"])
	}
}
