package collectorconfig

import (
	"fmt"
	"net/url"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
	"AtlHyper/model_v3/middleware"

	"sigs.k8s.io/yaml"
)

// sampleParams 与 testdata/station.yaml 对应的参数
func sampleParams() StationParams {
	return StationParams{
		ClusterName: "cluster-1",
		ClickHouse:  ClickHouseParams{Address: "127.0.0.1:9000", Database: "atlhyper", Retention: 168 * time.Hour},
		Scrape:      ScrapeParams{Kubelet: true, Ingress: true, CiliumEnvoy: true, CiliumDrops: true},
		Memory:      MemoryParams{LimitMiB: 2200, SpikeLimitMiB: 500},
		Queue:       QueueParams{Size: 1000, Consumers: 20},
	}
}

func renderTree(t *testing.T, p Params) map[string]any {
	t.Helper()
	content, err := Render(p)
	if err != nil {
		t.Fatal(err)
	}
	return parseTree(t, content)
}

func parseTree(t *testing.T, content []byte) map[string]any {
	t.Helper()
	var tree map[string]any
	if err := yaml.Unmarshal(content, &tree); err != nil {
		t.Fatal(err)
	}
	return tree
}

// leaves 把配置摊平成「路径 → 值」。写法不同、意思一样的先统一：网址里参数的先后、语句里连着的空格
func leaves(path string, node any, out map[string]string) {
	switch v := node.(type) {
	case map[string]any:
		for k, child := range v {
			leaves(path+"."+k, child, out)
		}
	case []any:
		out[path+".length"] = fmt.Sprint(len(v))
		for i, child := range v {
			leaves(fmt.Sprintf("%s[%d]", path, i), child, out)
		}
	case string:
		if u, err := url.Parse(v); err == nil && u.Scheme == "tcp" {
			u.RawQuery = u.Query().Encode()
			v = u.String()
		}
		out[path] = strings.Join(strings.Fields(v), " ")
	default:
		out[path] = fmt.Sprintf("%T %v", v, v)
	}
}

func differences(got, want map[string]any) []string {
	g, w := map[string]string{}, map[string]string{}
	leaves("", got, g)
	leaves("", want, w)
	var out []string
	for path, value := range w {
		if have, ok := g[path]; !ok {
			out = append(out, fmt.Sprintf("少了 %s = %s", path, value))
		} else if have != value {
			out = append(out, fmt.Sprintf("%s = %s，样本是 %s", path, have, value))
		}
	}
	for path, value := range g {
		if _, ok := w[path]; !ok {
			out = append(out, fmt.Sprintf("多了 %s = %s", path, value))
		}
	}
	sort.Strings(out)
	return out
}

func TestRender_StationMatchesSample(t *testing.T) {
	for _, d := range differences(renderTree(t, sampleParams()), stationSample(t)) {
		t.Error(d)
	}
}

// 对照：样本改动任何一处都要比得出来，否则上面那条通过说明不了什么
func TestDifferences_SeesEveryKindOfChange(t *testing.T) {
	sample, err := os.ReadFile("testdata/station.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"limit_mib: 2200", "limit_mib: 2201"},
		{"    timeout: 15s\n", ""},
		{"compress=lz4", "compress=zstd"},
		{"      - logs\n", ""},
		{"insecure_skip_verify: true", "insecure_skip_verify: \"true\""},
	} {
		altered := strings.Replace(string(sample), change[0], change[1], 1)
		changed := altered != string(sample)
		if got := len(differences(parseTree(t, []byte(altered)), parseTree(t, sample))) > 0; got != changed {
			t.Errorf("%q → %q：比出差别 = %v，要 %v", change[0], change[1], got, changed)
		}
	}
}

// 每个组件都在用、管道里写的每个编号都有定义、每条管道都有接收与导出：
// 定义了没接上的组件采集器不会报错；用了没定义的、两头缺一头的它拒绝启动
func TestRender_EveryComponentIsWired(t *testing.T) {
	layouts := map[string]config{"每台机器上的": agentParams().layout(), "每台机器上的，收日志": logParams().layout(), "每台机器上的，只收日志": logsOnlyParams().layout(), "每台机器上的，采 kubelet": kubeletParams().layout()}
	for scrape, params := range everyScrape() {
		p := sampleParams()
		p.Scrape = params
		layouts[scrape] = p.layout()
	}
	for name, c := range layouts {
		used := map[string][]string{"extensions": c.Service.Extensions}
		for id, pl := range c.Service.Pipelines {
			if len(pl.Receivers) == 0 || len(pl.Exporters) == 0 {
				t.Errorf("%s：管道 %s 缺接收或导出", name, id)
			}
			used["receivers"] = append(used["receivers"], pl.Receivers...)
			used["processors"] = append(used["processors"], pl.Processors...)
			used["exporters"] = append(used["exporters"], pl.Exporters...)
		}
		for section, defined := range map[string]components{"receivers": c.Receivers, "processors": c.Processors, "exporters": c.Exporters, "extensions": c.Extensions} {
			if len(defined) == 0 {
				t.Errorf("%s：%s 一个都没有", name, section)
			}
			for id := range defined {
				if !slices.Contains(used[section], id) {
					t.Errorf("%s：%s 里的 %s 没有接进管道", name, section, id)
				}
			}
			for _, id := range used[section] {
				if _, ok := defined[id]; !ok {
					t.Errorf("%s：管道用了 %s，%s 里没有", name, id, section)
				}
			}
		}
	}
}

// 只放行 Agent 查的那几个 kubelet 指标：Agent 加了一个、这里没放行时，页面会静默空白
func TestRender_KeepsKubeletMetricsAgentQueries(t *testing.T) {
	tree := renderTree(t, sampleParams())
	got := map[string]string{}
	leaves("", tree, got)
	dropUnlisted := got[".processors.filter/kubeletstats.metric_conditions[0]"]
	for _, name := range query.KubeletStatsMetrics {
		if !strings.Contains(dropUnlisted, `metric.name != "`+name+`"`) {
			t.Errorf("过滤条件没有放行 %s：%s", name, dropUnlisted)
		}
	}
	if n := strings.Count(dropUnlisted, "metric.name != "); n != len(query.KubeletStatsMetrics) {
		t.Errorf("放行了 %d 个，Agent 查 %d 个", n, len(query.KubeletStatsMetrics))
	}
}

func TestRender_ParamsLandInTheConfig(t *testing.T) {
	p := sampleParams()
	p.ClusterName = "cost$center"
	p.ClickHouse = ClickHouseParams{Address: "ch.example.com:9440", Database: "otel", Retention: 90 * time.Minute}
	p.Memory = MemoryParams{LimitMiB: 700, SpikeLimitMiB: 150}
	p.Queue = QueueParams{Size: 50, Consumers: 3}
	got := map[string]string{}
	leaves("", renderTree(t, p), got)
	for path, want := range map[string]string{
		".processors.resource.attributes[0].value":                  "cost$$center", // 采集器会展开 $，两个才是一个
		".processors.resource.attributes[1].value":                  "cost$$center",
		".exporters.clickhouse.endpoint":                            "tcp://ch.example.com:9440?compress=lz4&dial_timeout=10s",
		".exporters.clickhouse.database":                            "otel",
		".exporters.clickhouse.ttl":                                 "1h30m",
		".processors.memory_limiter.limit_mib":                      "float64 700",
		".processors.memory_limiter.spike_limit_mib":                "float64 150",
		".exporters.clickhouse.sending_queue.queue_size":            "float64 25600", // 50 批，一批 512 条
		".exporters.clickhouse.sending_queue.num_consumers":         "float64 3",
		".exporters.clickhouse/metrics.sending_queue.queue_size":    "float64 102400", // 指标放宽到 4 倍
		".exporters.clickhouse/metrics.sending_queue.num_consumers": "float64 3",
	} {
		if got[path] != want {
			t.Errorf("%s = %q，要 %q", path, got[path], want)
		}
	}
}

// 要登录的 ClickHouse 的密码：留在内存里的配置直接写着，里面的 $ 不会被当成变量；写成文件的只写从哪里读
func TestRender_ClickHousePassword(t *testing.T) {
	const password = "a$b${env:HOME}$$c"
	p := sampleParams()
	p.ClickHouse.Username, p.ClickHouse.Password, p.InMemory = "writer", password, true
	content, err := Render(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, exporter := range []string{"clickhouse", "clickhouse/metrics"} {
		if got := section(t, asCollectorReads(t, content), "exporters::"+exporter).ToStringMap()["password"]; got != password {
			t.Errorf("%s 拿到的密码是 %#v", exporter, got)
		}
	}
	p.InMemory = false
	if _, err := Render(p); err == nil || strings.Contains(err.Error(), password) {
		t.Errorf("要写成文件的不许带密码，报错里也不带：%v", err)
	}
	p.ClickHouse.Password = ""
	p.Accounts.List = []middleware.Account{{Kind: middleware.KindRedis, Namespace: "shop", Name: "cache", Password: password}}
	if _, err := Render(p); err == nil || strings.Contains(err.Error(), password) {
		t.Errorf("中间件的账号没有另抄一份时也一样：%v", err)
	}
}

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *StationParams)
		want   []string // 报错里要有的
	}{
		{"都对", func(*StationParams) {}, nil},
		{"什么都没给", func(p *StationParams) { *p = StationParams{} }, []string{"集群名", "地址", "库名", "保留时长", "内存上限", "发送队列"}},
		{"集群名只有空白", func(p *StationParams) { p.ClusterName = " \n" }, []string{"集群名"}},
		{"地址没有端口", func(p *StationParams) { p.ClickHouse.Address = "127.0.0.1" }, []string{"主机:端口"}},
		{"端口不是数", func(p *StationParams) { p.ClickHouse.Address = "127.0.0.1:native" }, []string{"端口不对"}},
		{"地址没有主机", func(p *StationParams) { p.ClickHouse.Address = ":9000" }, []string{"主机:端口"}},
		{"库名里有别的字符", func(p *StationParams) { p.ClickHouse.Database = "a-b" }, []string{"库名"}},
		{"保留时长写错单位", func(p *StationParams) { p.ClickHouse.Retention = 168 * time.Second }, []string{"保留时长"}},
		{"突增余量比上限大", func(p *StationParams) { p.Memory.SpikeLimitMiB = 2200 }, []string{"突增余量"}},
		{"队列为零", func(p *StationParams) { p.Queue.Size = 0 }, []string{"发送队列"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sampleParams()
			tc.change(&p)
			content, err := Render(p)
			if (err != nil) != (len(tc.want) > 0) {
				t.Fatalf("err = %v", err)
			}
			if err != nil && content != nil {
				t.Error("参数不对时不该给出内容")
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("报错里没有 %q：%v", part, err)
				}
			}
		})
	}
}

// 同样的参数每次生成的都一样：内容变了才需要重启采集器
func TestRender_IsStable(t *testing.T) {
	first, err := Render(sampleParams())
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, _ := Render(sampleParams())
		if !reflect.DeepEqual(first, again) {
			t.Fatal("两次生成的不一样")
		}
	}
}
