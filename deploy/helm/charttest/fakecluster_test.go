package charttest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// fakeCluster 够 helm 的 lookup 用的假 API：只答发现接口与命名空间、Secret、存储卷申请的读取，别的一律 404。
// 空的集群里也有 kube-system
type fakeCluster struct {
	server *httptest.Server
	secret *corev1.Secret // releaseNS 里的
	claim  *corev1.PersistentVolumeClaim
	// forbidSecrets 装的人没有读 Secret 的权限
	forbidSecrets bool
}

func newFakeCluster(t *testing.T) *fakeCluster {
	t.Helper()
	c := &fakeCluster{}
	mux := http.NewServeMux()
	answer := func(path string, body any) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, body) })
	}
	answer("/version", map[string]string{"major": "1", "minor": "33", "gitVersion": "v1.33.1"})
	answer("/api", metav1.APIVersions{TypeMeta: metav1.TypeMeta{Kind: "APIVersions"}, Versions: []string{"v1"}})
	answer("/apis", metav1.APIGroupList{TypeMeta: metav1.TypeMeta{Kind: "APIGroupList", APIVersion: "v1"}})
	answer("/api/v1", metav1.APIResourceList{TypeMeta: metav1.TypeMeta{Kind: "APIResourceList", APIVersion: "v1"}, GroupVersion: "v1", APIResources: []metav1.APIResource{
		{Name: "namespaces", Kind: "Namespace", Verbs: metav1.Verbs{"get", "list"}},
		{Name: "secrets", Kind: "Secret", Namespaced: true, Verbs: metav1.Verbs{"get", "list"}},
		{Name: "persistentvolumeclaims", Kind: "PersistentVolumeClaim", Namespaced: true, Verbs: metav1.Verbs{"get", "list"}},
	}})
	answer("/api/v1/namespaces/kube-system", corev1.Namespace{TypeMeta: metav1.TypeMeta{Kind: "Namespace", APIVersion: "v1"}, ObjectMeta: metav1.ObjectMeta{Name: "kube-system"}})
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
		if c.claim == nil || c.claim.Name != r.PathValue("name") {
			writeJSON(w, http.StatusNotFound, status(http.StatusNotFound, metav1.StatusReasonNotFound))
			return
		}
		writeJSON(w, http.StatusOK, c.claim)
	})
	c.server = httptest.NewServer(mux)
	t.Cleanup(c.server.Close)
	return c
}

// withSecret 集群里已经有这个安装的 Secret
func (c *fakeCluster) withSecret(name string, data map[string]string) *fakeCluster {
	c.secret = &corev1.Secret{TypeMeta: metav1.TypeMeta{Kind: "Secret", APIVersion: "v1"}, ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: releaseNS}, Data: map[string][]byte{}}
	for k, v := range data {
		c.secret.Data[k] = []byte(v)
	}
	return c
}

func (c *fakeCluster) withClaim(name string) *fakeCluster {
	c.claim = &corev1.PersistentVolumeClaim{TypeMeta: metav1.TypeMeta{Kind: "PersistentVolumeClaim", APIVersion: "v1"}, ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: releaseNS}}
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
