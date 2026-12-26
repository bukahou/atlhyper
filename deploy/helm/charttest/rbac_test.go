package charttest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
)

// grant 一项权限：「API 组/资源 动词」
func grants(role *rbacv1.ClusterRole) map[string]bool {
	out := map[string]bool{}
	for _, rule := range role.Rules {
		for _, group := range rule.APIGroups {
			for _, resource := range rule.Resources {
				for _, verb := range rule.Verbs {
					out[group+"/"+resource+" "+verb] = true
				}
			}
		}
	}
	return out
}

var (
	typedCall  = regexp.MustCompile(`(CoreV1|AppsV1|BatchV1|NetworkingV1|DiscoveryV1|AutoscalingV2|MetricsV1beta1)\(\)\.(\w+)\([^()]*\)\.(\w+)\(`)
	appsPatch  = regexp.MustCompile(`apps\.(\w+)\(namespace\)\.Patch\(`)
	dynamicGVR = regexp.MustCompile(`GroupVersionResource\{\s*Group:\s*"([^"]+)",\s*Version:\s*"[^"]+",\s*Resource:\s*"([^"]+)"`)
	apiGroups  = map[string]string{"CoreV1": "", "AppsV1": "apps", "BatchV1": "batch", "NetworkingV1": "networking.k8s.io",
		"DiscoveryV1": "discovery.k8s.io", "AutoscalingV2": "autoscaling", "MetricsV1beta1": "metrics.k8s.io"}
	metricsResources = map[string]string{"nodemetricses": "nodes", "podmetricses": "pods"}
)

// agentCalls Agent 代码里对 K8s 的全部调用，写成与 grants 相同的样子
func agentCalls(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, dir := range []string{"sdk/impl/k8s", "repository/k8s"} {
		files, err := filepath.Glob(filepath.Join(repoRoot, "atlhyper_agent_v2", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s 下没有源文件：%v", dir, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, call := range typedCall.FindAllStringSubmatch(string(content), -1) {
				resource, verb := strings.ToLower(call[2]), strings.ToLower(call[3])
				if verb == "getlogs" {
					resource, verb = resource+"/log", "get"
				}
				if real := metricsResources[resource]; real != "" {
					resource = real
				}
				out[apiGroups[call[1]]+"/"+resource+" "+verb] = true
			}
			for _, call := range appsPatch.FindAllStringSubmatch(string(content), -1) {
				out["apps/"+strings.ToLower(call[1])+" patch"] = true
			}
			for _, gvr := range dynamicGVR.FindAllStringSubmatch(string(content), -1) {
				out[gvr[1]+"/"+gvr[2]+" list"] = true
			}
		}
	}
	return out
}

func isWrite(grant string) bool {
	return !strings.HasSuffix(grant, " get") && !strings.HasSuffix(grant, " list") && !strings.HasSuffix(grant, " watch")
}

// collectorGrants 采集器要的：给应用发来的数据标上 Pod、工作负载（k8sattributes）、按 Pod 找抓取目标；抓 kubelet 时还要发现节点、
// 读它的统计接口（Pod 与容器的用量）与 /metrics（存储卷的用量）
func collectorGrants(kubelet bool) map[string]bool {
	out := map[string]bool{}
	for _, resource := range []string{"/pods", "/namespaces", "apps/replicasets"} {
		for _, verb := range []string{" get", " list", " watch"} {
			out[resource+verb] = true
		}
	}
	if kubelet {
		for _, grant := range []string{"/nodes get", "/nodes list", "/nodes watch", "/nodes/stats get", "/nodes/metrics get"} {
			out[grant] = true
		}
	}
	return out
}

func stationGrants(t *testing.T, set ...string) map[string]bool {
	t.Helper()
	ms := mustRender(t, render{set: append([]string{"secrets.existingSecret=s"}, set...)})
	return grants(get[*rbacv1.ClusterRole](t, ms, "ClusterRole", releaseNS+"-"+releaseName+"-station"))
}

// Station 的权限正好是代码与采集器用到的：用到的都给了；多给的只能是读，且是代码会读的资源。只读那一档一项写权限都没有
func TestRBAC_StationMatchesCode(t *testing.T) {
	calls := agentCalls(t)
	for _, must := range []string{"/pods delete", "/nodes patch", "/pods/log get", "apps/statefulsets patch", "metrics.k8s.io/nodes list", "argoproj.io/applications list"} {
		if !calls[must] {
			t.Fatalf("没有从代码里认出 %q，这条测试的认法过时了：%v", must, calls)
		}
	}
	for _, tc := range []struct {
		set       []string
		readOnly  bool
		collector map[string]bool
	}{
		{nil, false, collectorGrants(true)},
		{[]string{"station.rbac.readOnly=true"}, true, collectorGrants(true)},
		{[]string{"station.collector.scrape.kubelet=false"}, false, collectorGrants(false)},
		{[]string{"telemetry.enabled=false"}, false, nil},
	} {
		given := stationGrants(t, tc.set...)
		for call := range calls {
			if given[call] == (tc.readOnly && isWrite(call)) {
				t.Errorf("%v：代码用到的 %q 给了 = %v", tc.set, call, given[call])
			}
		}
		for need := range tc.collector {
			if !given[need] {
				t.Errorf("%v：采集器缺 %q", tc.set, need)
			}
		}
		for g := range given {
			resource, _, _ := strings.Cut(g, " ")
			read := !isWrite(g) && !strings.HasSuffix(g, " watch") && (calls[resource+" get"] || calls[resource+" list"])
			if !calls[g] && !read && !tc.collector[g] {
				t.Errorf("%v：多给了 %q", tc.set, g)
			}
		}
	}
}

// 等于能进任何 Pod 的 nodes/proxy 在哪一档都没有
func TestRBAC_NoNodesProxy(t *testing.T) {
	for g := range stationGrants(t) {
		if strings.HasPrefix(g, "/nodes/proxy") {
			t.Errorf("不该有 %q", g)
		}
	}
}

// 关掉读 Secret：只少这一样，别的不变
func TestRBAC_WithoutSecrets(t *testing.T) {
	all, without := stationGrants(t), stationGrants(t, "station.rbac.readSecrets=false")
	for g := range all {
		if want := !strings.HasPrefix(g, "/secrets"); without[g] != want {
			t.Errorf("%q 给了 = %v，want %v", g, without[g], want)
		}
	}
	if len(all) != len(without)+2 {
		t.Errorf("应当只少 get 与 list 两项：%d → %d", len(all), len(without))
	}
}
