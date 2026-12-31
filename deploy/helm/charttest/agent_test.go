package charttest

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	stationconfig "AtlHyper/atlhyper_station/config"
)

func agentOf(t *testing.T, ms manifests) corev1.PodSpec {
	t.Helper()
	return get[*appsv1.DaemonSet](t, ms, "DaemonSet", releaseName+"-agent").Spec.Template.Spec
}

// agentCollectorOf 每台节点上那一个采集器的配置，做法同 collectorOf
func agentCollectorOf(t *testing.T, ms manifests) collectorConfig {
	t.Helper()
	return generated(t, ms, "agent", "agent", stationconfig.LoadAgentCollectorParams)
}

// scrapeTarget 去哪抓 node-exporter
func scrapeTarget(t *testing.T, c collectorConfig) string {
	t.Helper()
	job := c.scrapeJob("node-exporter")
	if job == nil {
		t.Fatalf("没有抓 node-exporter：%s", c.raw)
	}
	return fmt.Sprint(job["static_configs"].([]any)[0].(map[string]any)["targets"].([]any)[0])
}

// 每台节点一个 Pod、一个容器：自己读节点，读的就是挂进来的那几个目录；推去的就是接收应用数据的那个 Service
func TestAgent_ReadsOwnNodeAndPushesToStation(t *testing.T) {
	ms := mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)})
	spec := agentOf(t, ms)
	if got := containerNames(allContainers(spec)); !slices.Equal(got, []string{"agent"}) {
		t.Errorf("容器是 %v", got)
	}
	c := agentCollectorOf(t, ms)
	container := containerOf(t, ms, "agent", "agent")
	if !slices.Equal(container.Command, []string{"/app/atlhyper-agent"}) || container.Image != containerOf(t, ms, "station", "station").Image {
		t.Errorf("跑的要是 Station 镜像里的另一个程序：%s %v", container.Image, container.Command)
	}
	// 读的目录都挂了节点上对应的那一个，只读；节点上后来挂的盘也看得到
	onNode := map[string]string{}
	for _, v := range spec.Volumes {
		if v.HostPath != nil {
			onNode[v.Name] = v.HostPath.Path
		}
	}
	paths := c.Receivers["node_metrics"]["paths"].(map[string]any)
	for key, want := range map[string]string{"proc": "/proc", "sys": "/sys", "root": "/"} {
		i := slices.IndexFunc(container.VolumeMounts, func(m corev1.VolumeMount) bool { return m.MountPath == paths[key] })
		if i < 0 || onNode[container.VolumeMounts[i].Name] != want || !container.VolumeMounts[i].ReadOnly {
			t.Errorf("%s 读的是 %v，没有把节点的 %s 只读挂在那里：%+v", key, paths[key], want, container.VolumeMounts)
			continue
		}
		if p := container.VolumeMounts[i].MountPropagation; key == "root" && (p == nil || *p != corev1.MountPropagationHostToContainer) {
			t.Errorf("节点上后来挂的盘看不到：%v", p)
		}
	}
	// Station 按这一项找镜像标签：要是这个 Pod 里真有的容器
	if !strings.Contains(fmt.Sprint(c.Processors["resource/pod"]), "key:k8s.container.name value:agent") {
		t.Errorf("没有写明是哪个容器：%v", c.Processors["resource/pod"])
	}

	station, err := url.Parse(fmt.Sprint(c.Exporters["otlp_http"]["endpoint"]))
	if err != nil {
		t.Fatal(err)
	}
	service, namespace, _ := strings.Cut(strings.TrimSuffix(station.Hostname(), ".svc"), ".")
	ports := get[*corev1.Service](t, ms, "Service", service).Spec.Ports
	if namespace != releaseNS || !slices.ContainsFunc(ports, func(p corev1.ServicePort) bool { return p.Name == "otlp-http" && fmt.Sprint(p.Port) == station.Port() }) {
		t.Errorf("推去的 %s 不是接收数据的 Service 的 HTTP 端口：%+v", station, ports)
	}
	if spec.DNSPolicy != corev1.DNSClusterFirstWithHostNet {
		t.Errorf("用节点的网络时要写明 dnsPolicy，否则认不得集群里的 Service 名：%s", spec.DNSPolicy)
	}
	if !slices.Contains(spec.Tolerations, corev1.Toleration{Operator: corev1.TolerationOpExists}) {
		t.Errorf("每台节点都要有，不管有什么污点：%v", spec.Tolerations)
	}
}

// 它用节点的网络：开的端口都只听本机，从别处连不到；几个端口不重复，在 K8s 里登记了（同一台上撞了时 Pod 说得出原因）；
// 探针连的就是采集器的健康检查。端口改了，用到它的地方都跟着改
// 自己用的两个只听本机；收应用数据的两个听在节点的地址上（只收本节点来的，由程序自己拦），让应用直接送 Station 时不开
func TestAgent_ListensOnlyOnLoopback(t *testing.T) {
	for name, tc := range map[string]struct {
		set  []string
		want []string
	}{
		"默认":    {nil, []string{"19133", "19888", "19317", "19318"}},
		"准备换过来": {[]string{"agent.applications.route=prepare"}, []string{"19133", "19888", "19317", "19318"}},
		"直接送":   {[]string{"agent.applications.route=station"}, []string{"19133", "19888"}},
		"都改了": {[]string{"agent.ports.health=19233", "agent.ports.selfMetrics=19988", "agent.ports.applicationsGrpc=19417", "agent.ports.applicationsHttp=19418"},
			[]string{"19233", "19988", "19417", "19418"}},
	} {
		t.Run(name, func(t *testing.T) {
			ms := mustRender(t, render{cluster: newFakeCluster(t), set: tc.set})
			c := agentCollectorOf(t, ms)
			health := fmt.Sprint(c.Extensions["health_check"]["endpoint"])
			env := containerEnv(t, ms, "agent", "agent")
			listening := []string{health, env["AGENT_COLLECTOR_METRICS_ADDRESS"]}
			var ports []string
			for _, address := range listening {
				host, port, err := net.SplitHostPort(address)
				if err != nil || !net.ParseIP(host).IsLoopback() {
					t.Errorf("%s 不是只听本机", address)
				}
				ports = append(ports, port)
			}
			if apps := c.Receivers["pod_intake"]; apps != nil {
				for _, protocol := range []string{"grpc", "http"} {
					host, port, err := net.SplitHostPort(fmt.Sprint(apps[protocol]))
					if err != nil || host != env["NODE_IP"] {
						t.Errorf("应用的 %s 听在 %v，要听在节点的地址上", protocol, apps[protocol])
					}
					ports = append(ports, port)
				}
			}
			var registered []string
			for _, container := range agentOf(t, ms).Containers {
				for _, p := range container.Ports {
					if (p.HostIP != "127.0.0.1") != strings.HasPrefix(p.Name, "apps-") || p.HostPort != p.ContainerPort {
						t.Errorf("%s 的端口登记得不对：%+v", container.Name, p)
					}
					registered = append(registered, fmt.Sprint(p.ContainerPort))
				}
			}
			if !slices.Equal(ports, tc.want) || !slices.Equal(registered, tc.want) {
				t.Errorf("听的是 %v，登记的是 %v，want %v", listening, registered, tc.want)
			}
			agent := containerOf(t, ms, "agent", "agent")
			for name, probe := range map[string]*corev1.Probe{"存活": agent.LivenessProbe, "就绪": agent.ReadinessProbe} {
				if probe == nil || probe.HTTPGet == nil || net.JoinHostPort(probe.HTTPGet.Host, probe.HTTPGet.Port.String()) != health {
					t.Errorf("%s探针要连 %s：%+v", name, health, probe)
				}
			}
		})
	}
}

// 拿不到任何密钥（它的账号能做什么见 TestKubelet_TokenBelongsToTheSmallAccount）
func TestAgent_GetsNoSecrets(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	if refs := secretRefs(get[*appsv1.DaemonSet](t, ms, "DaemonSet", releaseName+"-agent")); len(refs) > 0 {
		t.Errorf("不该拿到密钥：%v", refs)
	}
}

// 节点上已有 node-exporter：抓指定的地址；$(NODE_IP) 换成节点自己的地址。
// 不再看节点的文件系统与进程，那是自己读节点才要的
// 每个程序的用量默认读；关着时 Agent 读出来的参数里也关着
func TestAgent_ProgramUsage(t *testing.T) {
	for set, want := range map[string]string{"agent.programUsage.enabled=true": "", "agent.programUsage.enabled=false": "false", "agent.programUsage.enabled=false,agent.nodeExporter.enabled=false": ""} {
		ms := mustRender(t, render{cluster: newFakeCluster(t), set: strings.Split(set, ",")})
		if got := containerEnv(t, ms, "agent", "agent")["AGENT_PROGRAM_USAGE"]; got != want {
			t.Errorf("%s：%q，要 %q", set, got, want)
		}
	}
}

func TestAgent_ExistingNodeExporter(t *testing.T) {
	for address, want := range map[string]string{"127.0.0.1:9100": "127.0.0.1:9100", "$(NODE_IP):9100": "from-status.hostIP:9100", "[$(NODE_IP)]:9100": "[from-status.hostIP]:9100"} {
		ms := mustRender(t, render{cluster: newFakeCluster(t), values: "agent: { nodeExporter: { enabled: false, existingAddress: \"" + address + "\" } }\n"})
		spec := agentOf(t, ms)
		if got := containerNames(spec.Containers); !slices.Equal(got, []string{"agent"}) {
			t.Errorf("%s：容器是 %v", address, got)
		}
		if spec.HostPID || slices.ContainsFunc(spec.Volumes, func(v corev1.Volume) bool { return v.HostPath != nil }) {
			t.Errorf("%s：不该再看节点的进程与文件系统", address)
		}
		c := agentCollectorOf(t, ms)
		if got := scrapeTarget(t, c); got != want {
			t.Errorf("抓的是 %s，want %s", got, want)
		}
		if strings.Contains(fmt.Sprint(c.Processors["resource/pod"]), "k8s.container.name") {
			t.Errorf("%s：node-exporter 不在这个 Pod 里，不该写是哪个容器", address)
		}
	}
}

// 不装遥测、或没有可采的时候没有 Agent；没有 node-exporter 时还有 kubelet 可采
func TestAgent_NotInstalledWhenNothingToCollect(t *testing.T) {
	nothing := render{cluster: newFakeCluster(t), set: []string{"agent.nodeExporter.enabled=false", "agent.kubelet.enabled=false"}}
	for name, tc := range map[string]struct {
		render
		installed bool
	}{"不装遥测": {variants(t)["lean"], false}, "没有可采的": {nothing, false}, "只有 kubelet": {variants(t)["no-node-exporter"], true}} {
		ms := mustRender(t, tc.render)
		if installed := ms.find("DaemonSet", releaseName+"-agent") != nil; installed != tc.installed {
			t.Errorf("%s：装了 Agent = %v", name, installed)
		}
		if !tc.installed && ms.find("ServiceAccount", releaseName+"-agent") != nil {
			t.Errorf("%s：没有 Agent，不该留着它的账号", name)
		}
	}
}

// 采集器自己限的内存跟着容器的上限走，做法同 Station 里的那一个；它小，占比低一些（程序自己的底子占得多）
func TestAgent_MemoryFollowsLimit(t *testing.T) {
	for _, tc := range []struct {
		set          string
		limit, spike float64
		goMemLimit   string
	}{
		{"", 307, 61, "409MiB"},
		{"agent.collector.resources.limits.memory=320Mi", 192, 38, "256MiB"},
		{"agent.collector.resources.limits.memory=null", 307, 61, ""},
	} {
		r := render{set: []string{"secrets.existingSecret=own"}}
		if tc.set != "" {
			r.set = append(r.set, tc.set)
		}
		ms := mustRender(t, r)
		limiter := agentCollectorOf(t, ms).Processors["memory_limiter"]
		if limiter["limit_mib"] != tc.limit || limiter["spike_limit_mib"] != tc.spike {
			t.Errorf("%q：限 %v、突增留 %v，want %v、%v", tc.set, limiter["limit_mib"], limiter["spike_limit_mib"], tc.limit, tc.spike)
		}
		if got, _ := goMemLimit(t, ms, "agent", "agent"); got != tc.goMemLimit {
			t.Errorf("%q：GOMEMLIMIT = %q，want %q", tc.set, got, tc.goMemLimit)
		}
	}
}

// 各台节点上装没装送节点指标来的 Agent，安装包告诉 Station：一直没收到时它才说得出是送不到，而不是没有装
func TestAgent_StationKnowsWhetherToExpectIt(t *testing.T) {
	for name, want := range map[string]bool{"full": true, "exposed": true, "no-node-exporter": false, "lean": false} {
		env := containerEnv(t, mustRender(t, variants(t)[name]), "station", "station")
		if got := env["AGENT_NODE_AGENTS_INSTALLED"] == "true"; got != want {
			t.Errorf("%s：告诉 Station 装了 = %v，要 %v", name, got, want)
		}
	}
}
