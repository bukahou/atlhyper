package collectorconfig

import (
	"maps"
	"regexp"
	"strings"
	"testing"
)

// 入口：Gateway 在哪个命名空间里都认得，名字拆得出后端的命名空间、服务、端口；Envoy 自己的别的连接不要
func TestIngress_GatewayInAnyNamespace(t *testing.T) {
	keep := ciliumEnvoyJob().MetricRelabel
	strip := regexp.MustCompile(`^replace_pattern\(attributes\["_cn"\], ("(?:\\.|[^"\\])*"), ""\)`)
	var prefix *regexp.Regexp
	for _, statement := range normalizeIngress().Metrics[0].Statements {
		if m := strip.FindStringSubmatch(statement); m != nil {
			prefix = regexp.MustCompile(ottlString(t, m[1]))
		}
	}
	if prefix == nil {
		t.Fatal("没有去掉前缀的那一句，这里的模拟要跟着改")
	}
	for cluster, want := range map[string]string{
		"ingress/cilium-gateway-public/shop_checkout_8080":     "shop_checkout_8080",
		"gateways/cilium-gateway-edge/billing_ledger-api_9000": "billing_ledger-api_9000",
		"kube-system/cilium-gateway-a-b/shop_web_80":           "shop_web_80",
		"kube-system/cilium-ingress/shop_web_80":               "", // Cilium 的 Ingress，不是 Gateway
		"xds-grpc-cilium":                                      "",
		"egress-cluster-tls":                                   "",
	} {
		got := kept(keep, map[string]string{labelMetricName: "envoy_cluster_upstream_rq_xx", "envoy_cluster_name": cluster})
		if got != (want != "") {
			t.Errorf("%s 留下 = %v", cluster, got)
		}
		if name := prefix.ReplaceAllString(cluster, ""); got && name != want {
			t.Errorf("%s 去掉前缀是 %q，要 %q", cluster, name, want)
		}
	}
}

// 补 Pod 信息：两个命名空间里有同名的 Pod 时补自己的那一个；UID 最准，其次是命名空间加名字，最后才是只有名字
func TestPodInfo_SameNameInAnotherNamespace(t *testing.T) {
	saved := clusterPods
	t.Cleanup(func() { clusterPods = saved })
	pod := func(ns, uid, workload string) map[string]string {
		return map[string]string{"k8s.pod.name": "db-0", "k8s.pod.uid": uid, "k8s.namespace.name": ns, "k8s.statefulset.name": workload, "k8s.pod.start_time": "2026-12-01T00:00:00Z"}
	}
	clusterPods = []map[string]string{pod("billing", "uid-billing", "billing-db"), pod("shop", "uid-shop", "shop-db")}
	for name, tc := range map[string]struct {
		own  map[string]string
		want string
	}{
		"带着 UID":    {map[string]string{"k8s.pod.uid": "uid-shop", "k8s.pod.name": "db-0"}, "shop-db"},
		"带着命名空间与名字": {map[string]string{"k8s.namespace.name": "shop", "k8s.pod.name": "db-0"}, "shop-db"},
		"只有名字":      {map[string]string{"k8s.pod.name": "db-0"}, "billing-db"}, // 分不出来，照旧取一个
	} {
		resource := maps.Clone(tc.own)
		attachPod(attachPodInfo(), resource, "")
		if resource["k8s.statefulset.name"] != tc.want {
			t.Errorf("%s：补成了 %v", name, resource)
		}
	}
}

// 探针打的不进链路：几种通行的写法都认；整段路径对得上才算，名字相近的业务接口不丢
func TestHealthSpans_WholePathOnly(t *testing.T) {
	var patterns []*regexp.Regexp
	attributes := map[string]bool{}
	condition := regexp.MustCompile(`^IsMatch\(attributes\["([^"]+)"\], ("(?:\\.|[^"\\])*")\)$`)
	for _, c := range dropHealthSpans().Traces.Span {
		m := condition.FindStringSubmatch(c)
		if m == nil {
			t.Fatalf("不认识的条件：%s", c)
		}
		attributes[m[1]] = true
		patterns = append(patterns, regexp.MustCompile(ottlString(t, m[2])))
	}
	if !attributes["http.route"] || !attributes["url.path"] {
		t.Errorf("路由与路径都要看：%v", attributes)
	}
	for path, want := range map[string]bool{
		"/actuator/health": true, "/actuator/health/liveness": true,
		"/healthz": true, "/healthz/ready": true, "/livez": true, "/readyz": true, "/readyz/ping": true,
		"/health": true, "/health/live": true, "/health/ready": true, "/q/health/started": true,
		"/-/healthy": true, "/-/ready": true,
		"/health/records/42": false, "/healthcare": false, "/api/health": false, "/api/v1/healthz": false, "/ready-to-ship": false,
		"/ready": false, "/live": false, "/status": false, "/actuator/metrics": false, "/": false, "/-/reload": false,
	} {
		for _, pattern := range patterns {
			if pattern.MatchString(path) != want {
				t.Errorf("%s 丢掉 = %v，要 %v（%s）", path, !want, want, strings.TrimSpace(pattern.String()))
			}
		}
	}
}
