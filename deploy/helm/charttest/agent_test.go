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
	rbacv1 "k8s.io/api/rbac/v1"

	stationconfig "AtlHyper/atlhyper_station/config"
)

func agentOf(t *testing.T, ms manifests) corev1.PodSpec {
	t.Helper()
	return get[*appsv1.DaemonSet](t, ms, "DaemonSet", releaseName+"-agent").Spec.Template.Spec
}

// agentCollectorOf 每台节点上那一个采集器的配置，做法同 collectorOf
func agentCollectorOf(t *testing.T, ms manifests) collectorConfig {
	t.Helper()
	return generated(t, ms, "agent", stationconfig.LoadAgentCollectorParams)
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

// 每台节点一个：node-exporter 与采集器。抓的就是同一个 Pod 里 node-exporter 听的地址，推去的就是接收应用数据的那个 Service
func TestAgent_ScrapesOwnNodeAndPushesToStation(t *testing.T) {
	ms := mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)})
	spec := agentOf(t, ms)
	if got := containerNames(allContainers(spec)); !slices.Equal(got, []string{"render-collector-config", "node-exporter", "collector"}) {
		t.Errorf("容器是 %v", got)
	}
	c := agentCollectorOf(t, ms)
	target := scrapeTarget(t, c)
	if args := containerOf(t, ms, "agent", "node-exporter").Args; !slices.Contains(args, "--web.listen-address="+target) {
		t.Errorf("抓的是 %s，node-exporter 听的是 %v", target, args)
	}
	// Station 按这一项找 node-exporter 的镜像标签：要是这个 Pod 里真有的容器
	if !strings.Contains(fmt.Sprint(c.Processors["resource/pod"]), "key:k8s.container.name value:node-exporter") {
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
// 探针连的就是采集器的健康检查
func TestAgent_ListensOnlyOnLoopback(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	c := agentCollectorOf(t, ms)
	health := fmt.Sprint(c.Extensions["health_check"]["endpoint"])
	env := containerEnv(t, ms, "agent", "render-collector-config")
	listening := []string{scrapeTarget(t, c), health, env["AGENT_COLLECTOR_METRICS_ADDRESS"]}
	var ports []string
	for _, address := range listening {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !net.ParseIP(host).IsLoopback() {
			t.Errorf("%s 不是只听本机", address)
		}
		ports = append(ports, port)
	}
	var registered []string
	for _, container := range agentOf(t, ms).Containers {
		for _, p := range container.Ports {
			if p.HostIP != "127.0.0.1" || p.HostPort != p.ContainerPort {
				t.Errorf("%s 的端口登记得不对：%+v", container.Name, p)
			}
			registered = append(registered, fmt.Sprint(p.ContainerPort))
		}
	}
	slices.Sort(ports)
	slices.Sort(registered)
	if !slices.Equal(ports, registered) || len(slices.Compact(ports)) != 3 {
		t.Errorf("听的是 %v，登记的是 %v", listening, registered)
	}
	collector := containerOf(t, ms, "agent", "collector")
	for name, probe := range map[string]*corev1.Probe{"存活": collector.LivenessProbe, "就绪": collector.ReadinessProbe} {
		if probe == nil || probe.HTTPGet == nil || net.JoinHostPort(probe.HTTPGet.Host, probe.HTTPGet.Port.String()) != health {
			t.Errorf("%s探针要连 %s：%+v", name, health, probe)
		}
	}
}

// 没有集群权限：不挂账号的凭据，也没有给它建账号、绑角色
func TestAgent_HasNoClusterAccess(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	spec := agentOf(t, ms)
	if spec.AutomountServiceAccountToken == nil || *spec.AutomountServiceAccountToken || spec.ServiceAccountName != "" {
		t.Errorf("不该有账号：%q", spec.ServiceAccountName)
	}
	for _, m := range ms {
		if b, ok := m.object.(*rbacv1.ClusterRoleBinding); ok && m.name != releaseNS+"-"+releaseName+"-station" {
			t.Errorf("只有 Station 该有集群权限：%+v", b)
		}
	}
	if refs := secretRefs(get[*appsv1.DaemonSet](t, ms, "DaemonSet", releaseName+"-agent")); len(refs) > 0 {
		t.Errorf("不该拿到密钥：%v", refs)
	}
}

// 节点上已有 node-exporter：只剩采集器，抓指定的地址；$(NODE_IP) 换成节点自己的地址。
// 不再看节点的文件系统与进程，那是 node-exporter 才要的
func TestAgent_ExistingNodeExporter(t *testing.T) {
	for address, want := range map[string]string{"127.0.0.1:9100": "127.0.0.1:9100", "$(NODE_IP):9100": "from-status.hostIP:9100", "[$(NODE_IP)]:9100": "[from-status.hostIP]:9100"} {
		ms := mustRender(t, render{cluster: newFakeCluster(t), values: "agent: { nodeExporter: { enabled: false, existingAddress: \"" + address + "\" } }\n"})
		spec := agentOf(t, ms)
		if got := containerNames(spec.Containers); !slices.Equal(got, []string{"collector"}) {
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

// 不装遥测、或不要节点指标时没有 Agent
func TestAgent_NotInstalledWhenNothingToCollect(t *testing.T) {
	for _, name := range []string{"lean", "no-node-exporter"} {
		if mustRender(t, variants(t)[name]).find("DaemonSet", releaseName+"-agent") != nil {
			t.Errorf("%s：不该有 Agent", name)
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
		{"", 153, 30, "204MiB"},
		{"agent.collector.resources.limits.memory=512Mi", 307, 61, "409MiB"},
		{"agent.collector.resources.limits.memory=null", 153, 30, ""},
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
		if got, _ := goMemLimit(t, ms, "agent", "collector"); got != tc.goMemLimit {
			t.Errorf("%q：GOMEMLIMIT = %q，want %q", tc.set, got, tc.goMemLimit)
		}
	}
}
