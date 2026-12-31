package config

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/collectorconfig"
)

func setAgentCollectorEnv(t *testing.T, changes map[string]string) {
	t.Helper()
	values := map[string]string{
		"NODE_NAME": "node-1", "POD_NAME": "agent-x7k2p", "POD_NAMESPACE": "observability", "POD_UID": "00000000-0000-0000-0000-000000000001",
		"AGENT_NODE_EXPORTER_ADDRESS": "127.0.0.1:19100", "AGENT_NODE_EXPORTER_CONTAINER": "node-exporter",
		"AGENT_STATION_URL": "http://station.example.com:4318", "AGENT_BUFFER": "15m",
		"AGENT_COLLECTOR_MEMORY_LIMIT_MIB": "150", "AGENT_COLLECTOR_MEMORY_SPIKE_MIB": "30",
		"AGENT_COLLECTOR_HEALTH_ADDRESS": "127.0.0.1:19133", "AGENT_COLLECTOR_METRICS_ADDRESS": "127.0.0.1:19888",
	}
	for k, v := range changes {
		values[k] = v
	}
	for k, v := range values {
		t.Setenv(k, v)
	}
}

func TestLoadAgentCollectorParams(t *testing.T) {
	want := collectorconfig.AgentParams{
		NodeName:       "node-1",
		NodeExporter:   collectorconfig.NodeExporterParams{Address: "127.0.0.1:19100", Container: "node-exporter"},
		Pod:            collectorconfig.PodParams{Name: "agent-x7k2p", Namespace: "observability", UID: "00000000-0000-0000-0000-000000000001"},
		StationURL:     "http://station.example.com:4318",
		Buffer:         15 * time.Minute,
		Memory:         collectorconfig.MemoryParams{LimitMiB: 150, SpikeLimitMiB: 30},
		HealthAddress:  "127.0.0.1:19133",
		MetricsAddress: "127.0.0.1:19888",
		Logs:           collectorconfig.LogParams{PositionDir: "/var/lib/atlhyper-agent"}, // 不写就不收
	}
	setAgentCollectorEnv(t, nil)
	if got, err := LoadAgentCollectorParams(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("err = %v，得到 %+v\n要 %+v", err, got, want)
	}

	// 用机器上已有的 node-exporter：不写是哪个容器
	setAgentCollectorEnv(t, map[string]string{"AGENT_NODE_EXPORTER_ADDRESS": "192.0.2.10:9100", "AGENT_NODE_EXPORTER_CONTAINER": ""})
	want.NodeExporter = collectorconfig.NodeExporterParams{Address: "192.0.2.10:9100"}
	if got, err := LoadAgentCollectorParams(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("err = %v，得到 %+v\n要 %+v", err, got, want)
	}
}

// 自己读这台机器：三个目录一起给
func TestLoadAgentCollectorParams_ReadsTheNodeItself(t *testing.T) {
	files := map[string]string{"AGENT_NODE_EXPORTER_ADDRESS": "", "AGENT_NODE_EXPORTER_CONTAINER": "agent",
		"AGENT_NODE_PROC": "/host/proc", "AGENT_NODE_SYS": "/host/sys", "AGENT_NODE_ROOT": "/host/root"}
	setAgentCollectorEnv(t, files)
	got, err := LoadAgentCollectorParams()
	want := collectorconfig.NodeExporterParams{Files: collectorconfig.NodeFiles{Proc: "/host/proc", Sys: "/host/sys", Root: "/host/root"}, Container: "agent"}
	if err != nil || got.NodeExporter != want {
		t.Errorf("err = %v，得到 %+v，要 %+v", err, got.NodeExporter, want)
	}
	files["AGENT_PROGRAM_USAGE"] = "false"
	setAgentCollectorEnv(t, files)
	if got, err := LoadAgentCollectorParams(); err != nil || !got.NodeExporter.SkipPrograms {
		t.Errorf("关着每个程序的用量：%+v %v", got.NodeExporter, err)
	}
	files["AGENT_PROGRAM_USAGE"] = "nope"
	setAgentCollectorEnv(t, files)
	if _, err := LoadAgentCollectorParams(); err == nil {
		t.Error("写错了的不当成开着")
	}
}

// 收哪些命名空间的容器日志：逗号分隔，两边的空格不算；空的与不写一样
func TestLoadAgentCollectorParams_LogNamespaces(t *testing.T) {
	for value, want := range map[string][]string{
		"":                nil,
		"shop":            {"shop"},
		"shop, billing":   {"shop", "billing"},
		" ":               {""}, // 不当成没写：交给后面核对，报出来
		"shop,,billing":   {"shop", "", "billing"},
		"Shop_1,billing,": {"Shop_1", "billing", ""},
	} {
		setAgentCollectorEnv(t, map[string]string{"AGENT_LOG_NAMESPACES": value, "AGENT_LOG_POSITION_DIR": "/data/positions"})
		got, err := LoadAgentCollectorParams()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Logs, collectorconfig.LogParams{Namespaces: want, PositionDir: "/data/positions"}) {
			t.Errorf("%q 读成 %q，记位置的目录 %q", value, got.Logs.Namespaces, got.Logs.PositionDir)
		}
	}
}

// 只收日志：去哪抓 node-exporter 可以不写
func TestLoadAgentCollectorParams_LogsOnly(t *testing.T) {
	setAgentCollectorEnv(t, map[string]string{"AGENT_NODE_EXPORTER_ADDRESS": "", "AGENT_NODE_EXPORTER_CONTAINER": "", "AGENT_LOG_NAMESPACES": "shop"})
	got, err := LoadAgentCollectorParams()
	if err != nil {
		t.Fatal(err)
	}
	if got.NodeExporter != (collectorconfig.NodeExporterParams{}) || !reflect.DeepEqual(got.Logs.Namespaces, []string{"shop"}) {
		t.Errorf("读成 %+v", got)
	}
}

// 采本机的 kubelet：写了端口就采，地址是这台机器自己的；IPv6 的也认
func TestLoadAgentCollectorParams_Kubelet(t *testing.T) {
	for _, tc := range []struct {
		ip, port, want string // want 以「!」开头的是报错里要有的
	}{
		{"192.0.2.10", "", ""}, // 只有机器的地址、没写端口：不采
		{"192.0.2.10", "10250", "192.0.2.10:10250"},
		{"2001:db8::10", "10250", "[2001:db8::10]:10250"},
		{"", "10250", "!NODE_IP"},
		{"192.0.2.10", "https", "!AGENT_KUBELET_PORT"},
	} {
		setAgentCollectorEnv(t, map[string]string{"NODE_IP": tc.ip, "AGENT_KUBELET_PORT": tc.port})
		got, err := LoadAgentCollectorParams()
		if missing, bad := strings.CutPrefix(tc.want, "!"); bad {
			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Errorf("%+v：报错里要有 %s：%v", tc, missing, err)
			}
		} else if err != nil || got.Kubelet.Address != tc.want {
			t.Errorf("%+v：读成 %q，err = %v", tc, got.Kubelet.Address, err)
		}
	}
	// 没有 node-exporter、不收日志，只采 kubelet 也行
	setAgentCollectorEnv(t, map[string]string{"AGENT_NODE_EXPORTER_ADDRESS": "", "AGENT_NODE_EXPORTER_CONTAINER": "", "NODE_IP": "192.0.2.10", "AGENT_KUBELET_PORT": "10250"})
	if _, err := LoadAgentCollectorParams(); err != nil {
		t.Error(err)
	}
}

// 收应用数据的两个端口听在这台机器自己的地址上，要一起给；只收应用的也算有事做
func TestLoadAgentCollectorParams_Apps(t *testing.T) {
	for _, tc := range []struct {
		ip, grpc, http, want string // want 以 ! 开头的是报错里要有的
	}{
		{"192.0.2.10", "19317", "19318", "192.0.2.10:19317 192.0.2.10:19318"},
		{"2001:db8::10", "19317", "19318", "[2001:db8::10]:19317 [2001:db8::10]:19318"},
		{"", "", "", " "}, {"192.0.2.10", "", "", " "},
		{"", "19317", "19318", "!NODE_IP"}, {"192.0.2.10", "19317", "", "!AGENT_APPS_HTTP_PORT"}, {"192.0.2.10", "", "19318", "!AGENT_APPS_GRPC_PORT"},
	} {
		setAgentCollectorEnv(t, map[string]string{"AGENT_NODE_EXPORTER_ADDRESS": "", "AGENT_NODE_EXPORTER_CONTAINER": "", "AGENT_LOG_NAMESPACES": "shop",
			"NODE_IP": tc.ip, "AGENT_APPS_GRPC_PORT": tc.grpc, "AGENT_APPS_HTTP_PORT": tc.http})
		got, err := LoadAgentCollectorParams()
		if missing, bad := strings.CutPrefix(tc.want, "!"); bad {
			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Errorf("%+v：报错里要有 %s：%v", tc, missing, err)
			}
		} else if err != nil || got.Apps.GRPC+" "+got.Apps.HTTP != tc.want {
			t.Errorf("%+v：读成 %+v，err = %v", tc, got.Apps, err)
		}
	}
	setAgentCollectorEnv(t, map[string]string{"AGENT_LOG_NAMESPACES": "", "NODE_IP": "192.0.2.10", "AGENT_APPS_GRPC_PORT": "19317", "AGENT_APPS_HTTP_PORT": "19318"})
	if _, err := LoadAgentCollectorParams(); err != nil {
		t.Error(err)
	}
}

// 除了哪个容器、收哪些日志，都要写；收日志时可以没有 node-exporter。一个都没写时一次说全
func TestLoadAgentCollectorParams_Problems(t *testing.T) {
	required := []string{
		"NODE_NAME", "POD_NAME", "POD_NAMESPACE", "POD_UID", "AGENT_NODE_EXPORTER_ADDRESS", "AGENT_STATION_URL", "AGENT_BUFFER",
		"AGENT_COLLECTOR_MEMORY_LIMIT_MIB", "AGENT_COLLECTOR_MEMORY_SPIKE_MIB", "AGENT_COLLECTOR_HEALTH_ADDRESS", "AGENT_COLLECTOR_METRICS_ADDRESS",
	}
	none := map[string]string{}
	for _, name := range required {
		none[name] = ""
	}
	for _, tc := range []struct {
		name    string
		changes map[string]string
		want    []string
	}{
		{"一个都没写", none, append(required, "AGENT_LOG_NAMESPACES")},
		{"哪样都没有", map[string]string{"AGENT_NODE_EXPORTER_ADDRESS": ""}, []string{"AGENT_NODE_PROC、", "AGENT_NODE_EXPORTER_ADDRESS（", "AGENT_KUBELET_PORT（", "AGENT_LOG_NAMESPACES（", "AGENT_APPS_GRPC_PORT", "主机:端口", "命名空间"}},
		{"时长写错", map[string]string{"AGENT_BUFFER": "fifteen minutes"}, []string{"AGENT_BUFFER"}},
		{"内存写错", map[string]string{"AGENT_COLLECTOR_MEMORY_LIMIT_MIB": "150Mi"}, []string{"AGENT_COLLECTOR_MEMORY_LIMIT_MIB"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setAgentCollectorEnv(t, tc.changes)
			_, err := LoadAgentCollectorParams()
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
