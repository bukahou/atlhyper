package collectorconfig

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/open-telemetry/opentelemetry-collector-contrib/processor/filterprocessor"
	"github.com/open-telemetry/opentelemetry-collector-contrib/processor/resourceprocessor"
	"github.com/open-telemetry/opentelemetry-collector-contrib/processor/transformprocessor"
	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/prometheusreceiver"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/processortest"
	"go.opentelemetry.io/collector/receiver/receivertest"

	"AtlHyper/model_v3/middleware"
)

func middlewareConfig(t *testing.T) *confmap.Conf {
	t.Helper()
	params := sampleParams()
	params.Scrape.Middleware = true
	content, err := Render(params)
	if err != nil {
		t.Fatal(err)
	}
	source, err := confmap.NewRetrievedFromYAML(content)
	if err != nil {
		t.Fatal(err)
	}
	conf, err := source.AsConf()
	if err != nil {
		t.Fatal(err)
	}
	return conf
}

func section(t *testing.T, conf *confmap.Conf, path string) *confmap.Conf {
	t.Helper()
	out, err := conf.Sub(path)
	if err != nil || len(out.ToStringMap()) == 0 {
		t.Fatalf("没有 %s：%v", path, err)
	}
	return out
}

// filled 像 receiver_creator 那样逐层把反引号里的换成那个 Pod 的地址，再像采集器那样把 $$ 换回 $
func filled(value any, endpoint string) any {
	switch v := value.(type) {
	case string:
		return strings.ReplaceAll(strings.ReplaceAll(v, "`endpoint`", endpoint), "$$", "$")
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = filled(v[i], endpoint)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for key := range v {
			out[key] = filled(v[key], endpoint)
		}
		return out
	}
	return value
}

// collected 真的接收器按生成的那一段去抓 page，真的处理器按管道里的先后走一遍，回每个点：名字{标签} = 数
func collected(t *testing.T, template, page string) map[string]float64 {
	t.Helper()
	conf := middlewareConfig(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = io.WriteString(w, page)
	}))
	defer server.Close()

	sink := new(consumertest.MetricsSink)
	var next consumer.Metrics = sink
	ids := conf.Get("service::pipelines::metrics/middleware::processors").([]any)
	for _, id := range slices.Backward(ids) {
		var factory processor.Factory
		switch kind, _, _ := strings.Cut(id.(string), "/"); {
		case id == processorUnwritable || kind == "memory_limiter": // 去掉没有读数的点、限内存，都不改这里的数
			continue
		case kind == "filter":
			factory = filterprocessor.NewFactory()
		case kind == "transform":
			factory = transformprocessor.NewFactory()
		case kind == "resource":
			factory = resourceprocessor.NewFactory()
		default:
			t.Fatalf("没有替 %s 起真的", id)
		}
		cfg := factory.CreateDefaultConfig()
		if err := section(t, conf, "processors::"+id.(string)).Unmarshal(cfg); err != nil {
			t.Fatalf("%s：%v", id, err)
		}
		p, err := factory.CreateMetrics(context.Background(), processortest.NewNopSettings(factory.Type()), cfg, next)
		if err != nil {
			t.Fatalf("%s：%v", id, err)
		}
		if err := p.Start(context.Background(), componenttest.NewNopHost()); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Shutdown(context.Background()) }()
		next = p
	}

	settings := section(t, conf, "receivers::"+receiverMiddleware+"::receivers::"+template+"::config").ToStringMap()
	job := settings["config"].(map[string]any)["scrape_configs"].([]any)[0].(map[string]any)
	job["scrape_interval"], job["scrape_timeout"] = "1s", "1s"
	factory := prometheusreceiver.NewFactory()
	cfg := factory.CreateDefaultConfig()
	if err := confmap.NewFromStringMap(filled(settings, strings.TrimPrefix(server.URL, "http://")).(map[string]any)).Unmarshal(cfg); err != nil {
		t.Fatal(err)
	}
	r, err := factory.CreateMetrics(context.Background(), receivertest.NewNopSettings(factory.Type()), cfg, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background(), componenttest.NewNopHost()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); sink.DataPointCount() == 0 && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	if err := r.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sink.AllMetrics()) == 0 {
		t.Fatal("一个点都没有收到")
	}
	return points(t, sink.AllMetrics()[0])
}

func points(t *testing.T, md pmetric.Metrics) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, rm := range md.ResourceMetrics().All() {
		if name, _ := rm.Resource().Attributes().Get("service.name"); name.AsString() != middleware.JobName {
			t.Errorf("service.name 是 %q，查询按 %q 找", name.AsString(), middleware.JobName)
		}
		for _, sm := range rm.ScopeMetrics().All() {
			for _, m := range sm.Metrics().All() {
				add := func(suffix string, attrs map[string]any, value float64) {
					key := m.Name() + suffix
					if len(attrs) > 0 {
						key += fmt.Sprint(attrs)
					}
					if _, dup := out[key]; dup {
						t.Errorf("%s 有两条", key)
					}
					out[key] = value
				}
				switch m.Type() {
				case pmetric.MetricTypeGauge:
					for _, p := range m.Gauge().DataPoints().All() {
						add("", p.Attributes().AsRaw(), p.DoubleValue())
					}
				case pmetric.MetricTypeSum:
					for _, p := range m.Sum().DataPoints().All() {
						add("", p.Attributes().AsRaw(), p.DoubleValue())
					}
				case pmetric.MetricTypeHistogram:
					for _, p := range m.Histogram().DataPoints().All() {
						add("_count", p.Attributes().AsRaw(), float64(p.Count()))
						add("_sum", p.Attributes().AsRaw(), p.Sum())
						if n := p.ExplicitBounds().Len(); n != 0 {
							t.Errorf("%s 带着分布的 %d 档", m.Name(), n)
						}
					}
				default:
					t.Errorf("%s 是 %s", m.Name(), m.Type())
				}
			}
		}
	}
	return out
}

func pageOf(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile("testdata/middleware/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// 从真的 TiDB、PD、TiKV 抓下来的（只截了要的几个指标），另加它们公布的别的：别的一条都不留
func TestMiddleware_KeepsOnlyTheNamedOnes(t *testing.T) {
	const others = `# TYPE go_goroutines gauge
go_goroutines 9
# TYPE tidb_tikvclient_request_seconds histogram
tidb_tikvclient_request_seconds_bucket{type="Get",le="0.1"} 5
tidb_tikvclient_request_seconds_bucket{type="Get",le="+Inf"} 5
tidb_tikvclient_request_seconds_sum{type="Get"} 1
tidb_tikvclient_request_seconds_count{type="Get"} 5
`
	for _, tc := range []struct {
		template, page string
		lines          int                // 一共留几条：一天多存多少按它算（次数与合计在库里是一行）
		want           map[string]float64 // 其中几条
	}{
		{"prometheus/tidb", "tidb", 19, map[string]float64{
			"up": 1, "process_resident_memory_bytes": 2.770878464e+09, "tidb_server_connections": 14,
			"tidb_server_execute_error_total" + "map[type:planner]": 5404 + 42 + 2 + 2 + 2 + 12,
			"tidb_server_execute_error_total" + "map[type:unknown]": 29,
		}},
		{"prometheus/pd", "pd-leader", 12, map[string]float64{
			"up": 1, "pd_cluster_statusmap[type:storage_capacity]": 1.463640956928e+12, "pd_cluster_statusmap[type:store_up_count]": 3,
			"pd_regions_statusmap[type:miss-peer-region-count]": 0,
		}},
		{"prometheus/pd", "pd-follower", 5, map[string]float64{"up": 1, "pd_regions_statusmap[type:down-peer-region-count]": 0}},
		{"prometheus/tikv", "tikv", 6, map[string]float64{"up": 1, "tikv_store_size_bytesmap[type:used]": 15101465521}},
	} {
		t.Run(tc.page, func(t *testing.T) {
			t.Parallel()
			got := collected(t, tc.template, pageOf(t, tc.page)+others)
			for key, want := range tc.want {
				if value, ok := got[key]; !ok || value != want {
					t.Errorf("%s：%s = %v（有没有：%v），要 %v", tc.page, key, value, ok, want)
				}
			}
			if len(got) != tc.lines {
				t.Errorf("%s 留了 %d 条，要 %d 条：%v", tc.page, len(got), tc.lines, got)
			}
		})
	}
}

// 语句：握手、关连接这些不算；它自己内部执行的不算进耗时
func TestMiddleware_TiDBStatements(t *testing.T) {
	page := `# TYPE tidb_server_query_total counter
tidb_server_query_total{resource_group="default",result="OK",type="Query"} 10
tidb_server_query_total{resource_group="other",result="OK",type="StmtExecute"} 5
tidb_server_query_total{resource_group="default",result="OK",type="Ping"} 1000
tidb_server_query_total{resource_group="default",result="Error",type="Query"} 2
# TYPE tidb_server_handle_query_duration_seconds histogram
tidb_server_handle_query_duration_seconds_bucket{db="",sql_type="Select",le="+Inf"} 12
tidb_server_handle_query_duration_seconds_sum{db="",sql_type="Select"} 3
tidb_server_handle_query_duration_seconds_count{db="",sql_type="Select"} 12
tidb_server_handle_query_duration_seconds_bucket{db="",sql_type="Update",le="+Inf"} 3
tidb_server_handle_query_duration_seconds_sum{db="",sql_type="Update"} 1
tidb_server_handle_query_duration_seconds_count{db="",sql_type="Update"} 3
tidb_server_handle_query_duration_seconds_bucket{db="",sql_type="internal",le="+Inf"} 900
tidb_server_handle_query_duration_seconds_sum{db="",sql_type="internal"} 900
tidb_server_handle_query_duration_seconds_count{db="",sql_type="internal"} 900
`
	got := collected(t, "prometheus/tidb", page)
	for key, want := range map[string]float64{
		"tidb_server_query_totalmap[result:OK]": 15, "tidb_server_query_totalmap[result:Error]": 2,
		middleware.DurationCount: 15, middleware.DurationSum: 4,
	} {
		if got[key] != want {
			t.Errorf("%s = %v，要 %v", key, got[key], want)
		}
	}
}

// 关着的时候一个部件都不留：没有接收方的管道采集器拒绝启动
func TestMiddleware_OffLeavesNothing(t *testing.T) {
	content, err := Render(sampleParams())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "middleware") || strings.Contains(string(content), extensionPodObserver) {
		t.Error("没有开，配置里却有")
	}
}
