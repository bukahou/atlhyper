package collectorconfig

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"AtlHyper/model_v3/metrics"
)

// remove 从配置里去掉一处；没有这一处时测试失败，免得写错路径还照样通过
func remove(t *testing.T, tree map[string]any, path ...string) {
	t.Helper()
	parent, last := at(t, tree, path[:len(path)-1]...), path[len(path)-1]
	if _, ok := parent[last]; !ok {
		t.Fatalf("样本里没有 %s", strings.Join(path, "."))
	}
	delete(parent, last)
}

func at(t *testing.T, tree map[string]any, path ...string) map[string]any {
	t.Helper()
	for _, key := range path {
		next, ok := tree[key].(map[string]any)
		if !ok {
			t.Fatalf("样本里没有 %s", strings.Join(path, "."))
		}
		tree = next
	}
	return tree
}

// removeItem 从一个列表里去掉对得上的那一项
func removeItem(t *testing.T, parent map[string]any, key string, match func(any) bool) {
	t.Helper()
	list := parent[key].([]any)
	var kept []any
	for _, item := range list {
		if !match(item) {
			kept = append(kept, item)
		}
	}
	if len(kept) != len(list)-1 {
		t.Fatalf("%s 里对得上的有 %d 项，要正好一项", key, len(list)-len(kept))
	}
	parent[key] = kept
}

func is(want string) func(any) bool { return func(item any) bool { return item == want } }

func jobNamed(name string) func(any) bool {
	return func(item any) bool { return item.(map[string]any)["job_name"] == name }
}

// 关掉一样，只有它用到的那几处一起没有，别的一个字都不变
func TestRender_StationWithoutSomeScrapes(t *testing.T) {
	withoutKubelet := func(t *testing.T, sample map[string]any) {
		remove(t, sample, "receivers", "receiver_creator/kubeletstats")
		remove(t, sample, "processors", "filter/kubeletstats")
		remove(t, sample, "extensions", "k8s_observer")
		remove(t, sample, "service", "pipelines", "metrics/kubeletstats")
		removeItem(t, at(t, sample, "service"), "extensions", is("k8s_observer"))
		remove(t, sample, "receivers", "prometheus/kubelet_volumes")
		for _, id := range []string{"filter/kubelet_volumes", "transform/kubelet_volumes", "groupbyattrs/kubelet_volumes"} {
			remove(t, sample, "processors", id)
		}
		remove(t, sample, "service", "pipelines", "metrics/kubelet_volumes")
	}
	withoutCiliumEnvoy := func(t *testing.T, sample map[string]any) {
		removeItem(t, at(t, sample, "receivers", "prometheus/ingress", "config"), "scrape_configs", jobNamed("cilium-envoy"))
		groups := at(t, sample, "processors", "transform/ingress_normalize")["metric_statements"].([]any)
		points, metrics := groups[0].(map[string]any), groups[1].(map[string]any)
		points["statements"] = points["statements"].([]any)[:3]
		metrics["statements"] = metrics["statements"].([]any)[:11]
	}
	withoutIngress := func(t *testing.T, sample map[string]any) {
		remove(t, sample, "receivers", "prometheus/ingress")
		remove(t, sample, "processors", "transform/ingress_normalize")
		remove(t, sample, "service", "pipelines", "metrics/ingress")
	}
	withoutPrometheus := func(t *testing.T, sample map[string]any) {
		remove(t, sample, "receivers", "prometheus")
		removeItem(t, at(t, sample, "service", "pipelines", "metrics"), "receivers", is("prometheus"))
	}
	for _, tc := range []struct {
		name   string
		scrape ScrapeParams
		change func(t *testing.T, sample map[string]any)
	}{
		{"不抓 kubelet", ScrapeParams{Ingress: true, CiliumEnvoy: true, CiliumDrops: true}, withoutKubelet},
		{"不抓入口", ScrapeParams{Kubelet: true, CiliumEnvoy: true, CiliumDrops: true}, withoutIngress},
		{"入口里不抓 Cilium 的那一种", ScrapeParams{Kubelet: true, Ingress: true, CiliumDrops: true}, withoutCiliumEnvoy},
		{"不抓丢包", ScrapeParams{Kubelet: true, Ingress: true, CiliumEnvoy: true}, withoutPrometheus},
		{"入口与丢包都不抓", ScrapeParams{Kubelet: true}, func(t *testing.T, sample map[string]any) {
			withoutPrometheus(t, sample)
			withoutIngress(t, sample)
		}},
		{"都不抓", ScrapeParams{}, func(t *testing.T, sample map[string]any) {
			withoutKubelet(t, sample)
			withoutPrometheus(t, sample)
			withoutIngress(t, sample)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sampleParams()
			p.Scrape = tc.scrape
			want := stationSample(t)
			tc.change(t, want)
			for _, d := range differences(renderTree(t, p), want) {
				t.Error(d)
			}
		})
	}
}

// 用要登录的 ClickHouse：账号写进配置，密码只写「从环境变量读」
func TestRender_ClickHouseAccount(t *testing.T) {
	p := sampleParams()
	p.ClickHouse.Username = "team$otel"
	want := stationSample(t)
	for _, id := range []string{"clickhouse", "clickhouse/metrics", "clickhouse/machines", "clickhouse/machine_apps", "clickhouse/machine_app_metrics"} {
		exporter := at(t, want, "exporters", id)
		exporter["username"] = "team$$otel" // 采集器会展开 $，两个才是一个
		exporter["password"] = "${env:CLICKHOUSE_PASSWORD}"
	}
	for _, d := range differences(renderTree(t, p), want) {
		t.Error(d)
	}
}

func stationSample(t *testing.T) map[string]any {
	t.Helper()
	content, err := os.ReadFile("testdata/station.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return parseTree(t, []byte(strings.Replace(string(content), "MACHINE_METRICS", strings.Join(metrics.MachineMetrics(), "|"), 1)))
}

// everyScrape 抓或不抓的全部组合
func everyScrape() map[string]ScrapeParams {
	out := map[string]ScrapeParams{}
	for i := range 16 {
		s := ScrapeParams{Kubelet: i&1 != 0, Ingress: i&2 != 0, CiliumEnvoy: i&4 != 0, CiliumDrops: i&8 != 0}
		out[fmt.Sprintf("%+v", s)] = s
	}
	return out
}
