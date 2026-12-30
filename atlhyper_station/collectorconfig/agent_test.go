package collectorconfig

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

// agentParams 与 testdata/agent.yaml 对应的参数
func agentParams() AgentParams {
	return AgentParams{
		NodeName:       "node-1",
		NodeExporter:   NodeExporterParams{Address: "127.0.0.1:19100", Container: "node-exporter"},
		Pod:            PodParams{Name: "agent-x7k2p", Namespace: "observability", UID: "00000000-0000-0000-0000-000000000001"},
		StationURL:     "http://station.example.com:4318",
		Buffer:         15 * time.Minute,
		Memory:         MemoryParams{LimitMiB: 150, SpikeLimitMiB: 30},
		HealthAddress:  "127.0.0.1:19133",
		MetricsAddress: "127.0.0.1:19888",
	}
}

func agentSample(t *testing.T) map[string]any {
	t.Helper()
	content, err := os.ReadFile("testdata/agent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	withList := strings.Replace(string(content), "regex: KEEP_LIST", "regex: "+metrics.NodeExporterKeepRegex(), 1)
	if withList == string(content) {
		t.Fatal("样本里没有保留名单的占位")
	}
	return parseTree(t, []byte(withList))
}

func TestRender_AgentMatchesSample(t *testing.T) {
	for _, d := range differences(renderTree(t, agentParams()), agentSample(t)) {
		t.Error(d)
	}
}

// node-exporter 不在这个 Pod 里（用机器上已有的那一个）：不写它是哪个容器，别的不变
func TestRender_AgentWithExistingNodeExporter(t *testing.T) {
	p := agentParams()
	p.NodeExporter = NodeExporterParams{Address: "192.0.2.10:9100"}
	want := agentSample(t)
	job := at(t, want, "receivers", "prometheus", "config")["scrape_configs"].([]any)[0].(map[string]any)
	job["static_configs"].([]any)[0].(map[string]any)["targets"] = []any{"192.0.2.10:9100"}
	removeItem(t, at(t, want, "processors", "resource/pod"), "attributes", func(item any) bool {
		return item.(map[string]any)["key"] == "k8s.container.name"
	})
	for _, d := range differences(renderTree(t, p), want) {
		t.Error(d)
	}
}

// 攒多久换算成排多少次抓取：不足一次的按一次算
func TestRender_AgentBuffer(t *testing.T) {
	for buffer, want := range map[time.Duration]string{
		15 * time.Second: "float64 1",
		50 * time.Second: "float64 4",
		time.Hour:        "float64 240",
	} {
		p := agentParams()
		p.Buffer = buffer
		got := map[string]string{}
		leaves("", renderTree(t, p), got)
		if size := got[".exporters.otlp_http.sending_queue.queue_size"]; size != want {
			t.Errorf("攒 %s：队列 %s，要 %s", buffer, size, want)
		}
	}
}

var nodeFiles = NodeFiles{Proc: "/host/proc", Sys: "/host/sys", Root: "/host/root"}

// 自己读这台机器：与去抓 node-exporter 只差从哪来这一处，多久一次、任务名、写明来自哪个 Pod、怎么送都一样
func TestRender_AgentReadsTheNodeItself(t *testing.T) {
	p := agentParams()
	want := p.layout()
	p.NodeExporter = NodeExporterParams{Files: nodeFiles, Container: "node-exporter"}
	got := p.layout()

	job := want.Receivers[receiverPrometheus].(prometheusReceiver).Config.ScrapeConfigs[0]
	read := readNode{Interval: job.Interval, Job: job.JobName, NodeName: job.Static[0].Labels["instance"], Paths: readNodePaths{"/host/proc", "/host/sys", "/host/root"}}
	want.Receivers = components{receiverNodeMetrics: read}
	metrics := want.Service.Pipelines["metrics"]
	metrics.Receivers = []string{receiverNodeMetrics}
	want.Service.Pipelines["metrics"] = metrics
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %+v\n要   %+v", got, want)
	}
	if _, err := Render(p); err != nil {
		t.Error(err)
	}
}

func TestAgentParams_Validate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p *AgentParams)
		want   []string // 报错里要有的
	}{
		{"都对", func(*AgentParams) {}, nil},
		{"用 https", func(p *AgentParams) { p.StationURL = "https://station.example.com:443" }, nil},
		{"什么都没给", func(p *AgentParams) { *p = AgentParams{} },
			[]string{"机器名", "node-exporter 的地址", "Pod", "Station 的地址", "攒", "内存上限", "健康检查的地址", "自身指标的地址"}},
		{"机器名只有空白", func(p *AgentParams) { p.NodeName = " " }, []string{"机器名"}},
		{"没有 node-exporter、不采 kubelet、也不收日志", func(p *AgentParams) { p.NodeExporter = NodeExporterParams{} }, []string{"node-exporter 的地址", "kubelet 的地址", "收日志的命名空间", "至少"}},
		{"kubelet 的地址没有端口", func(p *AgentParams) { p.Kubelet.Address = "192.0.2.10" }, []string{"kubelet 的地址", "主机:端口"}},
		{"说了是哪个容器、没说去哪抓", func(p *AgentParams) { *p = logParams(); p.NodeExporter.Address = "" }, []string{`"node-exporter"`, "没有写从哪来"}},
		{"既自己读又抓已有的", func(p *AgentParams) { p.NodeExporter.Files = nodeFiles }, []string{"127.0.0.1:19100", "两样都给了"}},
		{"机器的目录只给了一个", func(p *AgentParams) { p.NodeExporter = NodeExporterParams{Files: NodeFiles{Proc: "/host/proc"}} }, []string{"一起给", `"/host/proc"`}},
		{"机器的目录不是绝对路径", func(p *AgentParams) { p.NodeExporter = NodeExporterParams{Files: NodeFiles{"proc", "/sys", "/"}} }, []string{"绝对路径"}},
		{"没有 Pod 的 UID", func(p *AgentParams) { p.Pod.UID = "" }, []string{"Pod"}},
		{"Station 的地址没有协议", func(p *AgentParams) { p.StationURL = "station.example.com:4318" }, []string{"Station 的地址"}},
		{"Station 的地址没有端口", func(p *AgentParams) { p.StationURL = "http://station.example.com" }, []string{"Station 的地址", "端口"}},
		{"Station 的地址里有账号", func(p *AgentParams) { p.StationURL = "http://a:placeholder@station.example.com:4318" }, []string{"Station 的地址", "账号"}},
		{"攒得比一次抓取还短", func(p *AgentParams) { p.Buffer = 10 * time.Second }, []string{"攒"}},
		{"健康检查的地址没有主机", func(p *AgentParams) { p.HealthAddress = ":19133" }, []string{"健康检查的地址"}},
		{"突增余量比上限大", func(p *AgentParams) { p.Memory.SpikeLimitMiB = 150 }, []string{"突增余量"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := agentParams()
			tc.change(&p)
			_, err := Render(p)
			if (err != nil) != (len(tc.want) > 0) {
				t.Fatalf("err = %v", err)
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("报错里没有 %q：%v", part, err)
				}
			}
			if err != nil && strings.Contains(err.Error(), "placeholder") {
				t.Error("报错里带出了密码")
			}
		})
	}
}
