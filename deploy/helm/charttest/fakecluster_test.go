package charttest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// fakeCluster 够 helm 的 lookup 用的假 API：只答发现接口与命名空间、Secret、存储卷申请的读取，别的一律 404。
// 空的集群里也有 kube-system
type fakeCluster struct {
	server *httptest.Server
	secret *corev1.Secret // releaseNS 里的
	claims map[string]*corev1.PersistentVolumeClaim
	nodes  []corev1.Node
	// forbidSecrets 装的人没有读 Secret 的权限
	forbidSecrets bool
}

// discovered 假 API 说自己有哪些种类
var discovered = []metav1.APIResourceList{
	{GroupVersion: "v1", APIResources: []metav1.APIResource{
		clusterKind("namespaces", "Namespace"), clusterKind("nodes", "Node"), namespacedKind("secrets", "Secret"), namespacedKind("persistentvolumeclaims", "PersistentVolumeClaim"),
		namespacedKind("configmaps", "ConfigMap"), namespacedKind("services", "Service"), namespacedKind("serviceaccounts", "ServiceAccount"),
	}},
	{GroupVersion: "apps/v1", APIResources: []metav1.APIResource{
		namespacedKind("deployments", "Deployment"), namespacedKind("statefulsets", "StatefulSet"), namespacedKind("daemonsets", "DaemonSet"),
	}},
	{GroupVersion: "rbac.authorization.k8s.io/v1", APIResources: []metav1.APIResource{
		clusterKind("clusterroles", "ClusterRole"), clusterKind("clusterrolebindings", "ClusterRoleBinding"),
	}},
	{GroupVersion: "networking.k8s.io/v1", APIResources: []metav1.APIResource{namespacedKind("networkpolicies", "NetworkPolicy"), namespacedKind("ingresses", "Ingress")}},
	{GroupVersion: "gateway.networking.k8s.io/v1", APIResources: []metav1.APIResource{namespacedKind("httproutes", "HTTPRoute")}},
}

func namespacedKind(plural, kind string) metav1.APIResource {
	return metav1.APIResource{Name: plural, Kind: kind, Namespaced: true, Verbs: metav1.Verbs{"get", "list", "create"}}
}

func clusterKind(plural, kind string) metav1.APIResource {
	r := namespacedKind(plural, kind)
	r.Namespaced = false
	return r
}

func newFakeCluster(t *testing.T) *fakeCluster {
	t.Helper()
	c := &fakeCluster{claims: map[string]*corev1.PersistentVolumeClaim{}}
	mux := http.NewServeMux()
	answer := func(path string, body any) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, body) })
	}
	answer("/version", map[string]string{"major": "1", "minor": "33", "gitVersion": "v1.33.1"})
	answer("/api", metav1.APIVersions{TypeMeta: metav1.TypeMeta{Kind: "APIVersions"}, Versions: []string{"v1"}})
	// 较新的 helm 渲染时也会认一遍各种对象、看有没有同名的（install 一直如此）：安装包用到的种类都要列出来
	groups := metav1.APIGroupList{TypeMeta: metav1.TypeMeta{Kind: "APIGroupList", APIVersion: "v1"}}
	for _, l := range discovered {
		l.TypeMeta = metav1.TypeMeta{Kind: "APIResourceList", APIVersion: "v1"}
		group, version, grouped := strings.Cut(l.GroupVersion, "/")
		if !grouped {
			answer("/api/"+l.GroupVersion, l)
			continue
		}
		v := metav1.GroupVersionForDiscovery{GroupVersion: l.GroupVersion, Version: version}
		groups.Groups = append(groups.Groups, metav1.APIGroup{Name: group, Versions: []metav1.GroupVersionForDiscovery{v}, PreferredVersion: v})
		answer("/apis/"+l.GroupVersion, l)
	}
	answer("/apis", groups)
	answer("/api/v1/namespaces/kube-system", corev1.Namespace{TypeMeta: metav1.TypeMeta{Kind: "Namespace", APIVersion: "v1"}, ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}})
	mux.HandleFunc("GET /api/v1/nodes", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, corev1.NodeList{TypeMeta: metav1.TypeMeta{Kind: "NodeList", APIVersion: "v1"}, Items: c.nodes})
	})
	mux.HandleFunc("GET /api/v1/namespaces/"+releaseNS+"/secrets/{name}", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case c.forbidSecrets:
			writeJSON(w, http.StatusForbidden, status(http.StatusForbidden, metav1.StatusReasonForbidden))
		case c.secret == nil || c.secret.Name != r.PathValue("name"):
			writeJSON(w, http.StatusNotFound, status(http.StatusNotFound, metav1.StatusReasonNotFound))
		default:
			writeJSON(w, http.StatusOK, c.secret)
		}
	})
	mux.HandleFunc("GET /api/v1/namespaces/"+releaseNS+"/persistentvolumeclaims/{name}", func(w http.ResponseWriter, r *http.Request) {
		claim := c.claims[r.PathValue("name")]
		if claim == nil {
			writeJSON(w, http.StatusNotFound, status(http.StatusNotFound, metav1.StatusReasonNotFound))
			return
		}
		writeJSON(w, http.StatusOK, claim)
	})
	c.server = httptest.NewServer(mux)
	t.Cleanup(c.server.Close)
	return c
}

// leftBehind 上一次安装留下的对象带着 helm 写的归属；没有的话 helm 不肯接手
func leftBehind(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: releaseNS, Labels: map[string]string{"app.kubernetes.io/managed-by": "Helm"},
		Annotations: map[string]string{"meta.helm.sh/release-name": releaseName, "meta.helm.sh/release-namespace": releaseNS}}
}

// withSecret 集群里已经有这个安装的 Secret
func (c *fakeCluster) withSecret(name string, data map[string]string) *fakeCluster {
	c.secret = &corev1.Secret{TypeMeta: metav1.TypeMeta{Kind: "Secret", APIVersion: "v1"}, ObjectMeta: leftBehind(name), Data: map[string][]byte{}}
	for k, v := range data {
		c.secret.Data[k] = []byte(v)
	}
	return c
}

func (c *fakeCluster) withClaim(name string) *fakeCluster {
	c.claims[name] = &corev1.PersistentVolumeClaim{TypeMeta: metav1.TypeMeta{Kind: "PersistentVolumeClaim", APIVersion: "v1"}, ObjectMeta: leftBehind(name)}
	return c
}

// withNode 集群里有这样一台节点
func (c *fakeCluster) withNode(name string, labels map[string]string) *fakeCluster {
	c.nodes = append(c.nodes, corev1.Node{TypeMeta: metav1.TypeMeta{Kind: "Node", APIVersion: "v1"}, ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}})
	return c
}

func (c *fakeCluster) kubeconfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kubeconfig")
	content := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: fake
clusters: [{name: fake, cluster: {server: %q}}]
users: [{name: fake, user: {}}]
contexts: [{name: fake, context: {cluster: fake, user: fake}}]
`, c.server.URL)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func status(code int32, reason metav1.StatusReason) metav1.Status {
	return metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"}, Status: metav1.StatusFailure, Code: code, Reason: reason, Message: string(reason)}
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
