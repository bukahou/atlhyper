package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
)

// asProgramEnv 带上它重跑这个测试程序时，就是在跑 Station 程序本身
const asProgramEnv = "ATLHYPER_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgramEnv) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

var collectorEnv = []string{
	"AGENT_CLUSTER_ID=cluster-1", "AGENT_CLICKHOUSE_ENDPOINT=clickhouse://127.0.0.1:9000", "STATION_DATA_RETENTION=168h",
	"STATION_COLLECTOR_MEMORY_LIMIT_MIB=2200", "STATION_COLLECTOR_MEMORY_SPIKE_MIB=500",
	"STATION_COLLECTOR_QUEUE_SIZE=1000", "STATION_COLLECTOR_QUEUE_CONSUMERS=20",
}

var agentCollectorEnv = []string{
	"NODE_NAME=node-1", "POD_NAME=agent-x7k2p", "POD_NAMESPACE=observability", "POD_UID=00000000-0000-0000-0000-000000000001",
	"AGENT_NODE_EXPORTER_ADDRESS=127.0.0.1:19100", "AGENT_NODE_EXPORTER_CONTAINER=node-exporter",
	"AGENT_STATION_URL=http://station.example.com:4318", "AGENT_BUFFER=15m",
	"AGENT_COLLECTOR_MEMORY_LIMIT_MIB=150", "AGENT_COLLECTOR_MEMORY_SPIKE_MIB=30",
	"AGENT_COLLECTOR_HEALTH_ADDRESS=127.0.0.1:19133", "AGENT_COLLECTOR_METRICS_ADDRESS=127.0.0.1:19888",
}

// runProgram 只带给的环境变量跑一次
func runProgram(t *testing.T, environ []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append([]string{asProgramEnv + "=1"}, environ...)
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// 不带参数时去跑现有的 Agent（这里没有配置，启动失败）；带子命令时只做子命令，不要求 Agent 必填的配置
func TestMain_RunsAgentUnlessSubcommand(t *testing.T) {
	if out, err := runProgram(t, nil); err == nil || !strings.Contains(out, "AGENT_MASTER_TOKEN") {
		t.Errorf("不带参数应去启动 Agent：%v\n%s", err, out)
	}
	if out, err := runProgram(t, nil, "render-config"); err == nil || !strings.Contains(out, "render-collector-config") || strings.Contains(out, "AGENT_MASTER_TOKEN") {
		t.Errorf("不认识的子命令要报错并列出认识的，不启动 Agent：%v\n%s", err, out)
	}
	if out, err := runProgram(t, nil, "--help"); err != nil || !strings.Contains(out, "render-collector-config") {
		t.Errorf("--help：%v\n%s", err, out)
	}
}

// 每个部署位置各生成各的，只要自己那一组环境变量；不写 --role 就是 Station 的
func TestRenderCollectorConfig_WritesFile(t *testing.T) {
	loadStation := func() (collectorconfig.Params, error) { return config.LoadCollectorParams() }
	loadAgent := func() (collectorconfig.Params, error) { return config.LoadAgentCollectorParams() }
	for _, tc := range []struct {
		name    string
		environ []string
		args    []string
		load    func() (collectorconfig.Params, error)
	}{
		{"不写部署位置", collectorEnv, nil, loadStation},
		{"Station", collectorEnv, []string{"--role", "station"}, loadStation},
		{"Agent", agentCollectorEnv, []string{"--role", "agent"}, loadAgent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "collector.yaml")
			if out, err := runProgram(t, tc.environ, append([]string{"render-collector-config", "--output", path}, tc.args...)...); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, kv := range tc.environ {
				k, v, _ := strings.Cut(kv, "=")
				t.Setenv(k, v)
			}
			params, err := tc.load()
			if err != nil {
				t.Fatal(err)
			}
			want, err := collectorconfig.Render(params)
			if err != nil {
				t.Fatal(err)
			}
			checkWritten(t, path, want)
		})
	}
}

func checkWritten(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("写进文件的与按同样参数生成的不一样：\n%s", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 { // 采集器用自己的账号读它
		t.Errorf("文件权限 %v", info.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(left) != 1 {
		t.Errorf("留下了别的文件：%v", left)
	}
}

// 参数缺了、不合法、没说写到哪：非零退出并说清缺什么，原来的文件不动
func TestRenderCollectorConfig_Problems(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collector.yaml")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		environ []string
		args    []string
		want    []string
	}{
		{"什么都没给", nil, []string{"--output", path}, []string{"AGENT_CLUSTER_ID", "AGENT_CLICKHOUSE_ENDPOINT", "STATION_DATA_RETENTION", "STATION_COLLECTOR_MEMORY_LIMIT_MIB"}},
		{"突增余量比上限大", append(collectorEnv[:len(collectorEnv):len(collectorEnv)], "STATION_COLLECTOR_MEMORY_SPIKE_MIB=9999"), []string{"--output", path}, []string{"突增余量"}},
		{"Agent 的什么都没给", nil, []string{"--role", "agent", "--output", path}, []string{"NODE_NAME", "AGENT_NODE_EXPORTER_ADDRESS", "AGENT_STATION_URL"}},
		{"部署位置写错", collectorEnv, []string{"--role", "node", "--output", path}, []string{`"node"`, "station", "agent"}},
		{"没说写到哪", collectorEnv, nil, []string{"--output"}},
		{"多写了参数", collectorEnv, []string{"--output", path, "extra"}, []string{"extra"}},
		{"目录不存在", collectorEnv, []string{"--output", filepath.Join(path, "none", "collector.yaml")}, []string{"collector.yaml"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runProgram(t, tc.environ, append([]string{"render-collector-config"}, tc.args...)...)
			if err == nil {
				t.Fatalf("要非零退出：%s", out)
			}
			for _, part := range tc.want {
				if !strings.Contains(out, part) {
					t.Errorf("没有说到 %q：%s", part, out)
				}
			}
			if got, _ := os.ReadFile(path); string(got) != "before" {
				t.Errorf("原来的文件被改成了 %q", got)
			}
		})
	}
}
