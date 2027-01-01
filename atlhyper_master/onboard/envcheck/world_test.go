package envcheck

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/slo"
)

var now = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func ago(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }

// installed 刚用安装包装好的一台机器：机器的指标与用量都到了，别的什么都没有接
func installed(kubelet string) Facts {
	own := map[string]string{"app.kubernetes.io/component": "station", "app.kubernetes.io/managed-by": "Helm",
		"app.kubernetes.io/instance": "atlhyper", "helm.sh/chart": "atlhyper-4.0.0"}
	pod := cluster.Pod{Summary: cluster.PodSummary{Name: "web-1", Namespace: "shop"}, Status: cluster.PodStatus{Phase: "Running", CPUUsage: "5m"}}
	return Facts{
		ClusterID: "shop", Online: true, HostsKnown: true,
		Freshness: &model.FreshnessResponse{EarliestReason: model.EarliestStarted, Signals: []model.SignalFreshnessItem{
			{Signal: "metrics", Status: model.FreshnessLive, LastDataAt: ago(20 * time.Second), LagSeconds: 20},
			{Signal: "traces", Status: model.FreshnessAbsent}, {Signal: "logs", Status: model.FreshnessAbsent}, {Signal: "slo", Status: model.FreshnessAbsent},
			{Signal: "k8s", Status: model.FreshnessLive, LastDataAt: ago(12 * time.Second), LagSeconds: 12},
		}},
		Snapshot: &cluster.ClusterSnapshot{
			ClusterID: "shop", FetchedAt: now.Add(-12 * time.Second), AgentNamespace: "atlhyper", Telemetry: cluster.TelemetryClickHouse, ProbeExport: cluster.ProbeExportOTLP,
			Nodes:        []cluster.Node{node("node-1", kubelet)},
			Namespaces:   []cluster.Namespace{namespace("atlhyper"), namespace("kube-system"), namespace("shop")},
			Pods:         []cluster.Pod{pod},
			Deployments:  []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}, {Summary: cluster.DeploymentSummary{Name: "coredns", Namespace: "kube-system"}}},
			StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "atlhyper-station", Namespace: "atlhyper"}, Labels: own}},
			Services: []cluster.Service{{Summary: cluster.ServiceSummary{Name: "atlhyper-otel-collector", Namespace: "atlhyper"},
				Ports: []cluster.ServicePort{{Port: 4317}, {Port: 4318}}}},
			OTel: &cluster.OTelSnapshot{NodeAgentsInstalled: true, Freshness: &cluster.SignalFreshness{EarliestAt: now.Add(-24 * time.Hour)},
				MetricsNodes: []metrics.NodeMetrics{{NodeName: "node-1"}}},
			Environment: &cluster.Environment{
				Version: kubelet, APIGroups: []string{"apps", "metrics.k8s.io"},
				ContainerLogs: &cluster.ContainerLogSources{Namespaces: []string{}, Received: []cluster.LogSource{}},
				Scrapes:       &cluster.CollectorScrapes{Ingress: true, CiliumEnvoy: true}, IngressScrapes: []cluster.IngressScrape{},
				Store: &cluster.StoreUsage{UsedBytes: 400 << 20, FreeBytes: 19 << 30, TotalBytes: 20 << 30, DayBytes: 300 << 20},
			},
		},
	}
}

func node(name, kubelet string) cluster.Node {
	return cluster.Node{Summary: cluster.NodeSummary{Name: name}, Info: cluster.NodeInfo{OperatingSystem: "linux", KubeletVersion: kubelet}}
}

func namespace(name string) cluster.Namespace {
	return cluster.Namespace{Summary: cluster.NamespaceSummary{Name: name}}
}

func service(name string) apm.APMService {
	return apm.APMService{Name: name, Namespace: "shop", Pod: name + "-1", K8sNamespace: "shop", SpanCount: 500}
}

func hostPathVolume(f Facts) {
	f.Snapshot.PersistentVolumes = []cluster.PersistentVolume{{CommonMeta: kube.CommonMeta{Name: "pvc-1"}, VolumeSourceType: "HostPath"}}
	f.Snapshot.PersistentVolumeClaims = []cluster.PersistentVolumeClaim{{CommonMeta: kube.CommonMeta{Name: "data", Namespace: "shop"}, VolumeName: "pvc-1"}}
}

// ingressPod 入口的一个 Pod：带官方安装包写的标签；ports 是声明了的端口名
func ingressPod(name string, labels map[string]string, ports ...string) cluster.Pod {
	p := cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "edge"}, Status: cluster.PodStatus{Phase: "Running", CPUUsage: "5m"}, Labels: labels}
	c := cluster.PodContainerDetail{Name: "controller"}
	for i, port := range ports {
		c.Ports = append(c.Ports, cluster.ContainerPort{Name: port, ContainerPort: int32(8000 + i)})
	}
	p.Containers = []cluster.PodContainerDetail{c}
	return p
}

var (
	nginxLabels = map[string]string{"app.kubernetes.io/name": "ingress-nginx", "app.kubernetes.io/component": "controller", "app.kubernetes.io/instance": "edge-nginx",
		"app.kubernetes.io/managed-by": "Helm", "helm.sh/chart": "ingress-nginx-4.15.1"}
	traefikLabels = map[string]string{"app.kubernetes.io/name": "traefik"}
	envoyLabels   = map[string]string{"k8s-app": "cilium-envoy"}
)

const nginxCommand = "helm upgrade edge-nginx ingress-nginx --repo https://kubernetes.github.io/ingress-nginx --version 4.15.1 --namespace edge --reuse-values --set controller.metrics.enabled=true"

// withNginx 用它的安装包装了社区版 ingress-nginx；ports 里有 metrics 就是开了指标
func withNginx(s *cluster.ClusterSnapshot, ports ...string) {
	s.Environment.IngressClasses = append(s.Environment.IngressClasses, cluster.EnvironmentClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"})
	s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "edge-nginx-controller", Namespace: "edge"}, Labels: nginxLabels})
	s.Pods = append(s.Pods, ingressPod("edge-nginx-1", nginxLabels, ports...))
}

func withTraefik(s *cluster.ClusterSnapshot, ports ...string) {
	s.Environment.IngressClasses = append(s.Environment.IngressClasses, cluster.EnvironmentClass{Name: "traefik", Controller: "traefik.io/ingress-controller", Default: true})
	s.Pods = append(s.Pods, ingressPod("traefik-1", traefikLabels, ports...))
}

// k3sNginx 样稿第一幅：k3s 单机，入口换成了 nginx（指标没有开），应用什么都没接，有一个域名从里面打不开
func k3sNginx() Facts {
	f := installed("v1.33.1+k3s1")
	s := f.Snapshot
	withNginx(s, "http", "https", "webhook")
	s.Environment.NodeAnnotations = []string{"flannel.alpha.coreos.com", "k3s.io"}
	s.Ingresses = []cluster.Ingress{{Summary: cluster.IngressSummary{Name: "web", Namespace: "shop"}, Spec: cluster.IngressSpec{IngressClassName: "nginx"}}}
	s.Routes = []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web"}}, {Host: "app.example.com", Backends: []string{"shop/web"}}}
	hostPathVolume(f)
	f.Hosts = []model.ProbeHostStatus{{Host: "app.example.com", Known: true}, {Host: "shop.example.com", Known: true, InsideBlocked: true}}
	return f
}

// ciliumAllOn 样稿第二幅：Cilium 的 Gateway，都接好了，有一个服务只送来一成链路
func ciliumAllOn() Facts {
	f := installed("v1.32.4+k0s")
	s := f.Snapshot
	s.Nodes = append(s.Nodes, node("node-2", "v1.32.4+k0s"))
	s.OTel.MetricsNodes = []metrics.NodeMetrics{warm("node-1"), warm("node-2")}
	s.Environment.GatewayClasses = []cluster.EnvironmentClass{{Name: "cilium", Controller: "io.cilium/gateway-controller"}}
	s.Environment.APIGroups = append(s.Environment.APIGroups, "cilium.io", "argoproj.io")
	s.Environment.Scrapes = &cluster.CollectorScrapes{Ingress: true, CiliumEnvoy: true, CiliumDrops: true}
	s.Environment.IngressScrapes = []cluster.IngressScrape{{Kind: cluster.IngressCilium, Reached: 2, Backends: 2}}
	s.Environment.ContainerLogs = &cluster.ContainerLogSources{Namespaces: []string{"database"},
		Received: []cluster.LogSource{{Namespace: "database", Workload: "StatefulSet/db", Container: 900}, {Namespace: "shop", Workload: "Deployment/checkout", App: 300}}}
	s.Namespaces = append(s.Namespaces, namespace("database"))
	s.Gateways = []cluster.Gateway{{Name: "main", Namespace: "edge", ClassName: "cilium"}}
	s.Routes = []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web"}}}
	s.ArgoApps = []cluster.ArgoApp{{Name: "shop"}}
	checkout := service("checkout")
	checkout.Weight = 10
	s.OTel.APMServices = []apm.APMService{service("web"), checkout}
	s.OTel.SLOIngress = []slo.IngressSLO{{ServiceKey: "shop/web"}}
	s.OTel.SLOWindows = map[string]*slo.SLOWindowData{"30d": {Current: []slo.IngressSLO{{ServiceKey: "shop/web"}}, Coverage: &slo.SLOWindowCoverage{IdleBackends: []string{"shop/admin"}}}}
	s.OTel.PacketDrops = &metrics.PacketDrops{Nodes: []metrics.NodeDrops{{Node: "node-1"}}}
	s.OTel.VolumesNow = []metrics.VolumeUsageNow{{Namespace: "database", PVC: "data"}}
	f.Hosts = []model.ProbeHostStatus{{Host: "shop.example.com", Known: true}}
	return f
}

func warm(name string) metrics.NodeMetrics {
	return metrics.NodeMetrics{NodeName: name, Temperature: metrics.NodeTemperature{CPUTempC: 48, Sensors: []metrics.TempSensor{{Chip: "coretemp"}}}}
}

// lines 一份结果写成几行，四类各在什么下面、说的哪一句
func lines(c model.EnvironmentCheck) string {
	var b strings.Builder
	phrase := func(p model.Phrase) string {
		raw, _ := json.Marshal(p.Params)
		if string(raw) == "{}" {
			return strings.TrimPrefix(p.Code, "environment.")
		}
		return strings.TrimPrefix(p.Code, "environment.") + string(raw)
	}
	fmt.Fprintf(&b, "%s\n", phrase(c.Summary))
	var tags []string
	for _, t := range c.Tags {
		tags = append(tags, phrase(t))
	}
	fmt.Fprintf(&b, "认出 %s\n", strings.Join(tags, " · "))
	items := func(title string, list []model.EnvironmentItem) {
		for _, it := range list {
			fmt.Fprintf(&b, "%s %s [%s] %s", title, it.Key, phrase(it.Tag), phrase(it.Why))
			if it.How != nil {
				fmt.Fprintf(&b, " → %s", strings.TrimSpace(strings.Join([]string{it.How.Kind, it.How.Code, it.How.Link, strings.Join(it.How.Hosts, ",")}, " ")))
			}
			if it.Missing != nil {
				fmt.Fprintf(&b, " 缺了 %s", phrase(*it.Missing))
			}
			b.WriteByte('\n')
		}
	}
	rows := func(title string, list []model.EnvironmentRow) {
		for _, r := range list {
			fmt.Fprintf(&b, "%s %s %s\n", title, r.Key, phrase(r.Text))
		}
	}
	items("要做", c.Todo)
	items("留意", c.Attention)
	rows("正常", c.Fine)
	rows("没有", c.Absent)
	rows("不知道", c.Unknown)
	return b.String()
}

// onePlaceEach 一样东西只在一处：同一个键不在两类里都有，也不在同一类里出现两次
func onePlaceEach(t *testing.T, c model.EnvironmentCheck) {
	t.Helper()
	seen := map[string]string{}
	place := func(where, key string) {
		if was, ok := seen[key]; ok {
			t.Errorf("%s 同时在「%s」与「%s」里", key, was, where)
		}
		seen[key] = where
	}
	for where, items := range map[string][]model.EnvironmentItem{"要处理": c.Todo, "留意": c.Attention} {
		for _, it := range items {
			place(where, it.Key)
		}
	}
	for where, rows := range map[string][]model.EnvironmentRow{"正常": c.Fine, "没有": c.Absent, "不知道": c.Unknown} {
		for _, r := range rows {
			place(where, r.Key)
		}
	}
}

func expect(t *testing.T, f Facts, want string) {
	t.Helper()
	onePlaceEach(t, Judge(f))
	got, want := strings.TrimSpace(lines(Judge(f))), strings.TrimSpace(strings.ReplaceAll(want, "\t", ""))
	if got != want {
		t.Errorf("得出\n%s\n\n应为\n%s", got, want)
	}
}
