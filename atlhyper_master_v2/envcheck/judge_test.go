package envcheck

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

const (
	upgrade = "helm upgrade atlhyper ./deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values --set "
	otlp    = "OTEL_EXPORTER_OTLP_ENDPOINT=http://atlhyper-otel-collector.atlhyper.svc:4317"
)

// 样稿第一幅：k3s + nginx，刚装好。nginx 的请求还采不到：说清楚，⛔ 不教人去开它的指标
func TestJudge_K3sNginx(t *testing.T) {
	expect(t, k3sNginx(), `
		summary.both{"attention":3,"todo":2}
		认出 tag.version{"distribution":"k3s","version":"1.33"} · tag.nodes{"count":1} · tag.ingress{"kinds":["ingress-nginx"]} · tag.no_mesh · tag.network{"kind":"Flannel"} · tag.no_apps
		要做 logs [state.off] logs.off → command `+upgrade+`agent.containerLogs.namespaces='{shop}' container_logs 缺了 logs.missing
		要做 traces [state.missing] traces.none → env `+otlp+` connect_apps 缺了 traces.missing
		留意 inside_blocked [state.look] inside.why{"count":1} → confirm_outside   shop.example.com
		留意 ingress_requests [state.not_yet] ingress.not_yet{"kinds":["ingress-nginx"]} 缺了 ingress.missing
		留意 ingress_nginx_retired [state.harmless] retired.why
		正常 k8s k8s.ok{"seconds":12}
		正常 node_metrics nodes.ok{"got":1,"total":1}
		正常 container_usage usage.ok{"got":1,"total":1}
		正常 probes probes.ok{"count":2}
		正常 store store.ok{"days":64,"used":419430400}
		正常 station station.ok
		没有 volumes volumes.host{"count":1}
		没有 packet_drops drops.other{"network":"Flannel"}
		没有 etcd etcd.datastore
		没有 temperature temperature.why`)
}

// 样稿第二幅：都接好了，只剩一件要留意
func TestJudge_AllOn(t *testing.T) {
	expect(t, ciliumAllOn(), `
		summary.attention{"attention":1}
		认出 tag.version{"distribution":"k0s","version":"1.32"} · tag.nodes{"count":2} · tag.ingress{"kinds":["Cilium"]} · tag.no_mesh · tag.network{"kind":"Cilium"} · tag.apps{"count":2} · tag.argocd
		留意 sampled [state.sampled{"percent":10}] sampled.scaled{"count":1,"services":["checkout"]} → link  connect_apps
		正常 k8s k8s.ok{"seconds":12}
		正常 ingress_requests ingress.ok{"backends":2,"kinds":["Cilium"]}
		正常 logs logs.both{"count":1,"namespaces":["database"]}
		正常 traces traces.ok{"count":2}
		正常 node_metrics nodes.ok{"got":2,"total":2}
		正常 container_usage usage.ok{"got":1,"total":1}
		正常 volumes volumes.ok{"count":1}
		正常 probes probes.ok{"count":1}
		正常 packet_drops drops.ok
		正常 store store.ok{"days":64,"used":419430400}
		正常 station station.ok`)
}

// k3s 自带的 Traefik，应用没接
func TestJudge_K3sTraefik(t *testing.T) {
	f := installed("v1.33.1+k3s1")
	f.Snapshot.Environment.IngressClasses = []cluster.EnvironmentClass{{Name: "traefik", Controller: "traefik.io/ingress-controller", Default: true}}
	f.Snapshot.Environment.NodeAnnotations = []string{"flannel.alpha.coreos.com"}
	expect(t, f, `
		summary.both{"attention":1,"todo":2}
		认出 tag.version{"distribution":"k3s","version":"1.33"} · tag.nodes{"count":1} · tag.ingress{"kinds":["Traefik"]} · tag.no_mesh · tag.network{"kind":"Flannel"} · tag.no_apps
		要做 logs [state.off] logs.off → command `+upgrade+`agent.containerLogs.namespaces='{shop}' container_logs 缺了 logs.missing
		要做 traces [state.missing] traces.none → env `+otlp+` connect_apps 缺了 traces.missing
		留意 ingress_requests [state.not_yet] ingress.not_yet{"kinds":["Traefik"]} 缺了 ingress.missing
		正常 k8s k8s.ok{"seconds":12}
		正常 node_metrics nodes.ok{"got":1,"total":1}
		正常 container_usage usage.ok{"got":1,"total":1}
		正常 store store.ok{"days":64,"used":419430400}
		正常 station station.ok
		没有 probes probes.none
		没有 packet_drops drops.other{"network":"Flannel"}
		没有 etcd etcd.datastore
		没有 temperature temperature.why`)
}

// 什么都没有：没有入口、没有 metrics-server、认不出网络插件，也说不出应用在哪个命名空间
func TestJudge_Nothing(t *testing.T) {
	f := installed("v1.31.0")
	f.Snapshot.Environment.APIGroups = []string{"apps"}
	f.Snapshot.Pods[0].Status.CPUUsage = ""
	f.Snapshot.Deployments = nil
	expect(t, f, `
		summary.todo{"todo":3}
		认出 tag.version{"distribution":"","version":"1.31"} · tag.nodes{"count":1} · tag.no_ingress · tag.no_mesh · tag.no_apps
		要做 logs [state.off] logs.off → command `+upgrade+`agent.containerLogs.namespaces='{your-namespace}' container_logs 缺了 logs.missing
		要做 traces [state.missing] traces.none → env `+otlp+` connect_apps 缺了 traces.missing
		要做 container_usage [state.missing] usage.no_server → link  metrics_server 缺了 usage.missing
		正常 k8s k8s.ok{"seconds":12}
		正常 node_metrics nodes.ok{"got":1,"total":1}
		正常 store store.ok{"days":64,"used":419430400}
		正常 station station.ok
		没有 ingress_requests ingress.none
		没有 probes probes.none
		没有 packet_drops drops.unknown
		没有 temperature temperature.why`)
}

// 还没有收到过这个集群的数据
func TestJudge_NoSnapshot(t *testing.T) {
	expect(t, Facts{ClusterID: "shop", Online: true}, "summary.waiting\n认出 \n")
}
