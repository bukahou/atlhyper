package collectorconfig

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"AtlHyper/common/metricnames"
)

// kubelet 的用量原来由 Station 去各台机器抓，现在由每台机器上的采集器抓本机的、推过来。入库的样子不能变。
//
// kubeletstats 给每条数据写哪几个资源属性：receiver/kubeletstatsreceiver/internal/kubelet/resource.go；
// 按发现到的节点各起一份时，receiver_creator 另外写上节点的名字与 UID：receiver/receivercreator/factory.go

func kubeletParams() AgentParams {
	p := agentParams()
	p.Kubelet = KubeletParams{Address: "192.0.2.10:10250"}
	return p
}

// usageFromKubelet kubeletstats 一次给出来的：一个 Pod、它的一个容器，各有要的与不要的指标
func usageFromKubelet(more map[string]string) (points []flowPoint) {
	pod := map[string]string{"k8s.pod.name": "checkout-0", "k8s.pod.uid": "00000000-0000-0000-0000-0000000000c0", "k8s.namespace.name": "shop"}
	maps.Copy(pod, more)
	container := maps.Clone(pod)
	container["k8s.container.name"] = "app"
	for _, name := range []string{metricnames.KubeletPodCPU, metricnames.KubeletPodMemory, "k8s.pod.memory.rss", "k8s.pod.network.io"} {
		points = append(points, flowPoint{name: name, resource: pod})
	}
	for _, name := range []string{metricnames.KubeletContainerCPU, metricnames.KubeletContainerMemory, "container.memory.rss"} {
		points = append(points, flowPoint{name: name, resource: container})
	}
	return points
}

func described(points []flowPoint) (lines []string) {
	for _, p := range points {
		lines = append(lines, fmt.Sprintf("%s 资源%v 数据点%v", p.name, p.resource, p.attrs))
	}
	slices.Sort(lines)
	return lines
}

// 两条路入库的逐列相同。唯一的差别：节点的 UID 没有了 —— 只有能读节点对象的账号查得到它，没有一处查询用它
func TestOwnKubelet_StoredTheSameAsBefore(t *testing.T) {
	station, agent := sampleParams().layout(), kubeletParams().layout()
	const nodeUID = "k8s.node.uid"
	for _, tc := range []struct {
		pipeline      string
		before, after []flowPoint
	}{
		{"metrics/kubeletstats", usageFromKubelet(map[string]string{"k8s.node.name": "node-1", nodeUID: "00000000-0000-0000-0000-0000000000a1"}), usageFromKubelet(nil)},
		{"metrics/kubelet_volumes", scrapedVolumes(station, true), scrapedVolumes(agent, false)},
	} {
		before := runPipeline(t, station, tc.pipeline, tc.before)
		for _, p := range before {
			delete(p.resource, nodeUID)
		}
		after := runPipeline(t, station, "metrics", runPipeline(t, agent, tc.pipeline, tc.after))
		got, want := described(after), described(before)
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%s：推过来入库的\n%s\n原来的\n%s", tc.pipeline, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// 抓的间隔、抓哪几组、只留哪些，和原来的逐项相同；连的是本机，⛔ 不要 nodes/proxy 的那种登录方式
func TestOwnKubelet_CollectsTheSame(t *testing.T) {
	station, agent := sampleParams().layout(), kubeletParams().layout()
	want := station.Receivers[receiverKubelet].(receiverCreator).Receivers["kubeletstats"].Config.(kubeletStatsReceive)
	want.Endpoint = "192.0.2.10:10250"
	if got := agent.Receivers[receiverOwnKubelet].(kubeletStatsReceive); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("得到 %+v\n要   %+v", got, want)
	}
	before := station.Receivers[receiverKubeletVolumes].(prometheusReceiver).Config.ScrapeConfigs[0]
	after := agent.Receivers[receiverKubeletVolumes].(prometheusReceiver).Config.ScrapeConfigs[0]
	if len(after.Discovery) != 0 || len(after.Static) != 1 || !slices.Equal(after.Static[0].Targets, []string{"192.0.2.10:10250"}) || len(after.Static[0].Labels) != 0 {
		t.Errorf("只抓本机的：%+v", after)
	}
	before.Discovery, after.Static = nil, nil
	if !reflect.DeepEqual(after, before) {
		t.Errorf("得到 %+v\n要   %+v", after, before)
	}
	for id, p := range agent.Processors {
		if original, ok := station.Processors[id]; ok && id != processorMemory && fmt.Sprint(p) != fmt.Sprint(original) {
			t.Errorf("%s 与 Station 里的不一样：%+v", id, p)
		}
	}
	if content, _ := Render(kubeletParams()); strings.Contains(string(content), "kubeConfig") {
		t.Error("auth_type: kubeConfig 经 API Server 转，要 nodes/proxy")
	}
}

// 反过来：不说明来自 kubelet 时，Station 会给它补上工作负载这些原来没有的列，上面那条要看得出来
func TestOwnKubelet_NeedsItsMark(t *testing.T) {
	agent := kubeletParams().layout()
	agent.Processors[processorFromKubelet] = resourceProcessor{Attributes: []attributeAction{insertAttribute("k8s.node.name", "node-1")}}
	stored := runPipeline(t, sampleParams().layout(), "metrics", runPipeline(t, agent, "metrics/kubeletstats", usageFromKubelet(nil)))
	if len(stored) == 0 || stored[0].resource["k8s.statefulset.name"] == "" {
		t.Errorf("没有看出来：%v", described(stored))
	}
}

// 整份配置：与样本逐项相同，比 agent.yaml 多出来的写在 agent_kubelet.yaml 里
func TestRender_AgentWithKubeletMatchesSample(t *testing.T) {
	content, err := os.ReadFile("testdata/agent_kubelet.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := overlay(agentSample(t), parseTree(t, content))
	for _, d := range differences(renderTree(t, kubeletParams()), want) {
		t.Error(d)
	}
}

// 没有 node-exporter、也不收日志，只采 kubelet 也行
func TestRender_AgentKubeletOnly(t *testing.T) {
	p := kubeletParams()
	p.NodeExporter = NodeExporterParams{}
	c := p.layout()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Service.Pipelines["metrics"]; ok || len(c.Service.Pipelines) != 3 {
		t.Errorf("管道 %v", slices.Sorted(maps.Keys(c.Service.Pipelines)))
	}
}
