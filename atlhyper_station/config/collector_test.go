package config

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/collectorconfig"
)

func setCollectorEnv(t *testing.T, changes map[string]string) {
	t.Helper()
	values := map[string]string{
		"AGENT_CLUSTER_ID": "cluster-1", "AGENT_CLICKHOUSE_ENDPOINT": "clickhouse://127.0.0.1:9000", "AGENT_CLICKHOUSE_DATABASE": "",
		"STATION_DATA_RETENTION": "168h", "STATION_COLLECTOR_MEMORY_LIMIT_MIB": "2200", "STATION_COLLECTOR_MEMORY_SPIKE_MIB": "500",
		"STATION_COLLECTOR_QUEUE_SIZE": "1000", "STATION_COLLECTOR_QUEUE_CONSUMERS": "20",
		"STATION_SCRAPE_KUBELET": "", "STATION_SCRAPE_INGRESS": "", "STATION_SCRAPE_CILIUM_ENVOY": "", "STATION_SCRAPE_CILIUM_DROPS": "", "STATION_SCRAPE_MIDDLEWARE": "", "STATION_CLICKHOUSE_USERNAME": "",
	}
	for k, v := range changes {
		values[k] = v
	}
	for k, v := range values {
		t.Setenv(k, v)
	}
}

func TestLoadCollectorParams(t *testing.T) {
	setCollectorEnv(t, nil)
	got, err := LoadCollectorParams()
	if err != nil {
		t.Fatal(err)
	}
	want := collectorconfig.StationParams{
		ClusterName: "cluster-1",
		ClickHouse:  collectorconfig.ClickHouseParams{Address: "127.0.0.1:9000", Database: "atlhyper", Retention: 168 * time.Hour},
		Scrape:      collectorconfig.ScrapeParams{Kubelet: true, Ingress: true, CiliumEnvoy: true, CiliumDrops: true, Middleware: true}, // 没写就都抓
		Memory:      collectorconfig.MemoryParams{LimitMiB: 2200, SpikeLimitMiB: 500},
		Queue:       collectorconfig.QueueParams{Size: 1000, Consumers: 20},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %+v\n要   %+v", got, want)
	}
}

// 可以不写的几项：抓不抓各有各的开关，ClickHouse 的账号
func TestLoadCollectorParams_Options(t *testing.T) {
	all := collectorconfig.ScrapeParams{Kubelet: true, Ingress: true, CiliumEnvoy: true, CiliumDrops: true, Middleware: true}
	noMiddleware := all
	noMiddleware.Middleware = false
	noKubelet, noIngress, noEnvoy, noDrops := all, all, all, all
	noKubelet.Kubelet, noIngress.Ingress, noEnvoy.CiliumEnvoy, noDrops.CiliumDrops = false, false, false, false
	for _, tc := range []struct {
		name     string
		changes  map[string]string
		scrape   collectorconfig.ScrapeParams
		username string
	}{
		{"都写成 true", map[string]string{"STATION_SCRAPE_KUBELET": "true", "STATION_SCRAPE_INGRESS": "true", "STATION_SCRAPE_CILIUM_ENVOY": "true", "STATION_SCRAPE_CILIUM_DROPS": "true"}, all, ""},
		{"不抓 kubelet", map[string]string{"STATION_SCRAPE_KUBELET": "false"}, noKubelet, ""},
		{"不抓入口", map[string]string{"STATION_SCRAPE_INGRESS": "false"}, noIngress, ""},
		{"入口里不抓 Cilium 的", map[string]string{"STATION_SCRAPE_CILIUM_ENVOY": "false"}, noEnvoy, ""},
		{"不抓丢包", map[string]string{"STATION_SCRAPE_CILIUM_DROPS": "false"}, noDrops, ""},
		{"不收中间件", map[string]string{"STATION_SCRAPE_MIDDLEWARE": "false"}, noMiddleware, ""},
		{"有账号", map[string]string{"STATION_CLICKHOUSE_USERNAME": "writer"}, all, "writer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setCollectorEnv(t, tc.changes)
			got, err := LoadCollectorParams()
			if err != nil {
				t.Fatal(err)
			}
			if got.Scrape != tc.scrape || got.ClickHouse.Username != tc.username {
				t.Errorf("得到 %+v、账号 %q\n要   %+v、账号 %q", got.Scrape, got.ClickHouse.Username, tc.scrape, tc.username)
			}
		})
	}
}

// 少了、写错了都要指出是哪个变量
func TestLoadCollectorParams_Problems(t *testing.T) {
	for _, tc := range []struct {
		name    string
		changes map[string]string
		want    []string
	}{
		{"没有集群名", map[string]string{"AGENT_CLUSTER_ID": ""}, []string{"AGENT_CLUSTER_ID"}},
		{"没有 ClickHouse 地址", map[string]string{"AGENT_CLICKHOUSE_ENDPOINT": ""}, []string{"AGENT_CLICKHOUSE_ENDPOINT"}},
		{"几个都没有", map[string]string{"AGENT_CLUSTER_ID": "", "STATION_DATA_RETENTION": "", "STATION_COLLECTOR_QUEUE_SIZE": ""},
			[]string{"AGENT_CLUSTER_ID", "STATION_DATA_RETENTION", "STATION_COLLECTOR_QUEUE_SIZE"}},
		{"时长写错", map[string]string{"STATION_DATA_RETENTION": "seven days"}, []string{"STATION_DATA_RETENTION"}},
		{"地址不是网址", map[string]string{"AGENT_CLICKHOUSE_ENDPOINT": "127.0.0.1:9000"}, []string{"AGENT_CLICKHOUSE_ENDPOINT", "clickhouse://主机:端口"}},
		{"开关写错", map[string]string{"STATION_SCRAPE_KUBELET": "yes", "STATION_SCRAPE_INGRESS": "auto", "STATION_SCRAPE_CILIUM_ENVOY": "off", "STATION_SCRAPE_CILIUM_DROPS": "ture"},
			[]string{"STATION_SCRAPE_KUBELET", "STATION_SCRAPE_INGRESS", "STATION_SCRAPE_CILIUM_ENVOY", "STATION_SCRAPE_CILIUM_DROPS"}},
		{"用的是网页接口的写法", map[string]string{"AGENT_CLICKHOUSE_ENDPOINT": "http://127.0.0.1:8123"}, []string{"AGENT_CLICKHOUSE_ENDPOINT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setCollectorEnv(t, tc.changes)
			_, err := LoadCollectorParams()
			if err == nil {
				t.Fatal("要报错")
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("报错里没有 %q：%v", part, err)
				}
			}
		})
	}
}

// 地址里带账号密码的不接：生成的配置写在磁盘上，密码会跟着落盘。报错里也不能带出来
func TestLoadCollectorParams_RefusesCredentials(t *testing.T) {
	for _, endpoint := range []string{"clickhouse://reader:placeholder-not-real@127.0.0.1:9000", "clickhouse://reader:placeholder-not-real@127.0.0.1:90%zz"} {
		setCollectorEnv(t, map[string]string{"AGENT_CLICKHOUSE_ENDPOINT": endpoint})
		_, err := LoadCollectorParams()
		if err == nil {
			t.Fatalf("%s：要报错", "带账号密码的地址")
		}
		if strings.Contains(err.Error(), "placeholder-not-real") {
			t.Error("报错里带出了密码")
		}
	}
}
