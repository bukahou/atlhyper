package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

func clearAgentEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "AGENT_") || key == "KUBECONFIG" {
			t.Setenv(key, "")
			os.Unsetenv(key)
		}
	}
}

// placeholderToken 测试用占位令牌（⛔ 不是真实令牌）
const placeholderToken = "atlk_placeholder-not-a-real-token"

// setRequiredAgentEnv 只填必填项（集群令牌），其余保持未设置
func setRequiredAgentEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AGENT_MASTER_TOKEN", placeholderToken)
}

func mustLoad(t *testing.T) AppConfig {
	t.Helper()
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

// 只配必填项（集群令牌）时的默认值（变量名与默认值改造前后都不变）
func TestLoad_Defaults(t *testing.T) {
	clearAgentEnv(t)
	setRequiredAgentEnv(t)
	c := mustLoad(t)
	want := AppConfig{
		Log:        LogConfig{Level: "info", Format: "text"},
		Agent:      AgentConfig{ClusterID: "", HealthAddr: ":8082"},
		Master:     MasterConfig{URL: "http://localhost:8081", Token: placeholderToken},
		Kubernetes: KubernetesConfig{KubeConfig: ""},
		Scheduler: SchedulerConfig{
			SnapshotInterval: 10 * time.Second, CommandPollInterval: 100 * time.Millisecond,
			HeartbeatInterval: 15 * time.Second, OTelCacheTTL: 10 * time.Second, OTelDashboardTTL: 30 * time.Second,
		},
		Timeout: TimeoutConfig{
			HTTPClient: 90 * time.Second, SnapshotCollect: 30 * time.Second, CommandPoll: 60 * time.Second,
			CommandExec: 60 * time.Second, CommandReport: 10 * time.Second, Heartbeat: 10 * time.Second,
		},
		ClickHouse: ClickHouseConfig{Endpoint: "", Database: "atlhyper", Timeout: 10 * time.Second, QueryMemoryMiB: 4096, ScrapeMiddleware: true},
		Probe:      ProbeConfig{Interval: 30 * time.Second, Timeout: 10 * time.Second, ConfigInterval: time.Minute},
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("默认配置:\n got %+v\nwant %+v", c, want)
	}
}

// 每个变量名都接上了
func TestLoad_EnvOverrides(t *testing.T) {
	clearAgentEnv(t)
	for k, v := range map[string]string{
		"AGENT_LOG_LEVEL": "debug", "AGENT_LOG_FORMAT": "json",
		"AGENT_CLUSTER_ID": "c1", "AGENT_HEALTH_ADDR": ":9000",
		"AGENT_MASTER_URL": "http://master.example.com:8081", "AGENT_MASTER_TOKEN": " atlk_placeholder-not-a-real-token\n",
		"AGENT_KUBECONFIG":        "/k/config",
		"AGENT_SNAPSHOT_INTERVAL": "1s", "AGENT_COMMAND_POLL_INTERVAL": "2s", "AGENT_HEARTBEAT_INTERVAL": "3s",
		"AGENT_OTEL_CACHE_TTL": "4s", "AGENT_OTEL_DASHBOARD_TTL": "5s",
		"AGENT_TIMEOUT_HTTP_CLIENT": "6s", "AGENT_TIMEOUT_SNAPSHOT_COLLECT": "7s", "AGENT_TIMEOUT_COMMAND_POLL": "8s",
		"AGENT_TIMEOUT_COMMAND_EXEC": "9s", "AGENT_TIMEOUT_COMMAND_REPORT": "10s", "AGENT_TIMEOUT_HEARTBEAT": "11s",
		"AGENT_CLICKHOUSE_ENDPOINT": "clickhouse://ch.example.com:9000", "AGENT_CLICKHOUSE_DATABASE": "otel",
		"AGENT_CLICKHOUSE_TIMEOUT": "12s", "AGENT_CLICKHOUSE_QUERY_MEMORY_MIB": "768", "AGENT_CONTRACT_CHECK_DELAY": "16s",
		"AGENT_PROBE_INTERVAL": "13s", "AGENT_PROBE_TIMEOUT": "14s", "AGENT_PROBE_CONFIG_INTERVAL": "15s",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector.example.com:4317",
	} {
		t.Setenv(k, v)
	}
	c := mustLoad(t)
	want := AppConfig{
		Log:        LogConfig{Level: "debug", Format: "json"},
		Agent:      AgentConfig{ClusterID: "c1", HealthAddr: ":9000"},
		Master:     MasterConfig{URL: "http://master.example.com:8081", Token: "atlk_placeholder-not-a-real-token"},
		Kubernetes: KubernetesConfig{KubeConfig: "/k/config"},
		Scheduler:  SchedulerConfig{SnapshotInterval: time.Second, CommandPollInterval: 2 * time.Second, HeartbeatInterval: 3 * time.Second, OTelCacheTTL: 4 * time.Second, OTelDashboardTTL: 5 * time.Second},
		Timeout:    TimeoutConfig{HTTPClient: 6 * time.Second, SnapshotCollect: 7 * time.Second, CommandPoll: 8 * time.Second, CommandExec: 9 * time.Second, CommandReport: 10 * time.Second, Heartbeat: 11 * time.Second},
		ClickHouse: ClickHouseConfig{Endpoint: "clickhouse://ch.example.com:9000", Database: "otel", Timeout: 12 * time.Second, QueryMemoryMiB: 768, ContractCheckDelay: 16 * time.Second, ScrapeMiddleware: true},
		Probe:      ProbeConfig{Interval: 13 * time.Second, Timeout: 14 * time.Second, ConfigInterval: 15 * time.Second, OTLPEndpoint: "http://collector.example.com:4317"},
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("覆盖后:\n got %+v\nwant %+v", c, want)
	}
}

// kubeconfig：AGENT_KUBECONFIG 优先，其次标准的 KUBECONFIG
func TestLoad_KubeConfigFallback(t *testing.T) {
	clearAgentEnv(t)
	setRequiredAgentEnv(t)
	t.Setenv("KUBECONFIG", "/std/config")
	if got := mustLoad(t).Kubernetes.KubeConfig; got != "/std/config" {
		t.Errorf("只有 KUBECONFIG 时 = %q", got)
	}
	t.Setenv("AGENT_KUBECONFIG", "/agent/config")
	if got := mustLoad(t).Kubernetes.KubeConfig; got != "/agent/config" {
		t.Errorf("两者都有时 = %q, want AGENT_KUBECONFIG", got)
	}
}

// 格式写错：返回错误并指出变量名，⛔ 不静默用默认值
func TestLoad_InvalidDurationFails(t *testing.T) {
	clearAgentEnv(t)
	setRequiredAgentEnv(t)
	t.Setenv("AGENT_SNAPSHOT_INTERVAL", "10")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_SNAPSHOT_INTERVAL") {
		t.Fatalf("应返回指出 AGENT_SNAPSHOT_INTERVAL 的错误，实际 %v", err)
	}
}

// 收哪些命名空间的容器日志、采集器主动去抓哪几样，经真的环境变量读：没设、没有告诉，是两回事
func TestLoad_CollectorSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		logs    []string // nil = 不知道
		scrapes *cluster.CollectorScrapes
	}{
		{"清单里没有告诉", nil, nil, nil},
		{"一个都没设", map[string]string{"AGENT_CONTAINER_LOG_NAMESPACES": NoLogNamespaces}, []string{}, nil},
		{"设了两个", map[string]string{"AGENT_CONTAINER_LOG_NAMESPACES": "database, shop"}, []string{"database", "shop"}, nil},
		{"都关着", map[string]string{"STATION_SCRAPE_INGRESS": "false", "STATION_SCRAPE_CILIUM_ENVOY": "true", "STATION_SCRAPE_CILIUM_DROPS": "false"}, nil, &cluster.CollectorScrapes{}},
		{"入口开着，Cilium 的关着", map[string]string{"STATION_SCRAPE_INGRESS": "true", "STATION_SCRAPE_CILIUM_ENVOY": "false", "STATION_SCRAPE_CILIUM_DROPS": "false"}, nil, &cluster.CollectorScrapes{Ingress: true}},
		{"没有写入口那一项：按默认的，抓", map[string]string{"STATION_SCRAPE_CILIUM_ENVOY": "true", "STATION_SCRAPE_CILIUM_DROPS": "false"}, nil, &cluster.CollectorScrapes{Ingress: true, CiliumEnvoy: true}},
		{"只告诉了一样：不知道", map[string]string{"STATION_SCRAPE_CILIUM_ENVOY": "true"}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearAgentEnv(t)
			setRequiredAgentEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			c := mustLoad(t).ClickHouse
			if got := c.LogNamespaces(); !reflect.DeepEqual(got, tc.logs) {
				t.Errorf("收日志的命名空间 %#v，应为 %#v", got, tc.logs)
			}
			if got := c.Scrapes(); !reflect.DeepEqual(got, tc.scrapes) {
				t.Errorf("抓的 %+v，应为 %+v", got, tc.scrapes)
			}
		})
	}
}

// 新数据在内存里留多久：没有给时只对自带的 ClickHouse（经本机地址连）留；给了按给的，太短太长不收
func TestClickHouse_HoldInMemory(t *testing.T) {
	for _, c := range []struct {
		endpoint, hold string
		want           time.Duration
		refused        bool
	}{
		{"clickhouse://127.0.0.1:9000", "", time.Minute, false},
		{"clickhouse://localhost:9000", "", time.Minute, false},
		{"clickhouse://[::1]:9000", "", time.Minute, false},
		{"clickhouse://reader:placeholder@ch.example.com:9000", "", 0, false},
		{"clickhouse://ch.example.com:9000", "30s", 30 * time.Second, false},
		{"clickhouse://127.0.0.1:9000", "0s", 0, false},
		{"clickhouse://127.0.0.1:9000", "5s", 0, true},
		{"clickhouse://127.0.0.1:9000", "10m", 0, true},
		{"clickhouse://127.0.0.1:9000", "-1m", 0, true},
	} {
		clearAgentEnv(t)
		t.Setenv("AGENT_MASTER_URL", "http://master.example.com:8081")
		t.Setenv("AGENT_MASTER_TOKEN", "atlk_placeholder-not-a-real-token")
		t.Setenv("AGENT_CLICKHOUSE_ENDPOINT", c.endpoint)
		if c.hold != "" {
			t.Setenv("AGENT_CLICKHOUSE_HOLD", c.hold)
		}
		cfg, err := Load()
		if (err != nil) != c.refused {
			t.Errorf("%s %q：%v", c.endpoint, c.hold, err)
		} else if err == nil && cfg.ClickHouse.HoldInMemory() != c.want {
			t.Errorf("%s %q：留 %s，要 %s", c.endpoint, c.hold, cfg.ClickHouse.HoldInMemory(), c.want)
		}
	}
}
