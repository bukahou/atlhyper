package config

import (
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
	want := collectorconfig.Params{
		Role: collectorconfig.RoleStation, ClusterName: "cluster-1",
		ClickHouse: collectorconfig.ClickHouseParams{Address: "127.0.0.1:9000", Database: "atlhyper", Retention: 168 * time.Hour},
		Memory:     collectorconfig.MemoryParams{LimitMiB: 2200, SpikeLimitMiB: 500},
		Queue:      collectorconfig.QueueParams{Size: 1000, Consumers: 20},
	}
	if got != want {
		t.Errorf("得到 %+v\n要   %+v", got, want)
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
