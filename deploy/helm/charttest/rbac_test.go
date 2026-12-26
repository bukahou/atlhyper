package charttest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// Agent 的权限正好是代码用到的：用到的都给了；多给的只能是读，且是代码会读的资源。只读那一档一项写权限都没有
func TestRBAC_AgentMatchesCode(t *testing.T) {
	calls := agentCalls(t)
	for _, must := range []string{"/pods delete", "/nodes patch", "/pods/log get", "apps/statefulsets patch", "metrics.k8s.io/nodes list", "argoproj.io/applications list"} {
		if !calls[must] {
			t.Fatalf("没有从代码里认出 %q，这条测试的认法过时了：%v", must, calls)
		}
	}
	for _, readOnly := range []bool{false, true} {
		value := "station.rbac.readOnly=false"
		if readOnly {
			value = "station.rbac.readOnly=true"
		}
		ms := mustRender(t, render{set: []string{"secrets.existingSecret=s", value}})
		given := grants(get[*rbacv1.ClusterRole](t, ms, "ClusterRole", releaseNS+"-"+releaseName+"-agent"))
		for call := range calls {
			if given[call] == (readOnly && isWrite(call)) {
				t.Errorf("只读 = %v 时，代码用到的 %q 给了 = %v", readOnly, call, given[call])
			}
		}
		for g := range given {
			resource, _, _ := strings.Cut(g, " ")
			used := slices.ContainsFunc([]string{" get", " list"}, func(verb string) bool { return calls[resource+verb] })
			if isWrite(g) && !calls[g] || !used {
				t.Errorf("只读 = %v 时多给了 %q", readOnly, g)
			}
		}
	}
}

// 采集器只读，且没有等于能进任何 Pod 的 nodes/proxy，也读不到 Secret
func TestRBAC_CollectorReadsOnly(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=s"}})
	given := grants(get[*rbacv1.ClusterRole](t, ms, "ClusterRole", releaseNS+"-"+releaseName+"-otel-collector"))
	for g := range given {
		if isWrite(g) || strings.HasPrefix(g, "/nodes/proxy") || strings.HasPrefix(g, "/secrets") {
			t.Errorf("采集器不该有 %q", g)
		}
	}
	for _, need := range []string{"/pods watch", "/namespaces watch", "apps/replicasets watch", "/endpoints watch", "/nodes watch", "/nodes/stats get"} {
		if !given[need] {
			t.Errorf("采集器缺 %q", need)
		}
	}
}
