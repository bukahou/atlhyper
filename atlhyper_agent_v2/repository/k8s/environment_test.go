package k8s

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"k8s.io/client-go/rest"

	"AtlHyper/model_v3/cluster"
)

func environmentFrom(t *testing.T, answers map[string]string) cluster.Environment {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, ok := answers[r.URL.Path]
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			body = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`
		case body == "forbidden":
			w.WriteHeader(http.StatusForbidden)
			body = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return (&environmentRepository{config: &rest.Config{Host: server.URL}}).ReadEnvironment(context.Background())
}

const k3sNginx = `{"kind":"IngressClassList","apiVersion":"networking.k8s.io/v1","items":[
	{"apiVersion":"networking.k8s.io/v1","kind":"IngressClass","metadata":{"name":"nginx","annotations":{"ingressclass.kubernetes.io/is-default-class":"true"}},"spec":{"controller":"k8s.io/ingress-nginx"}},
	{"apiVersion":"networking.k8s.io/v1","kind":"IngressClass","metadata":{"name":"traefik"},"spec":{"controller":"traefik.io/ingress-controller"}}]}`

func TestReadEnvironment(t *testing.T) {
	got := environmentFrom(t, map[string]string{
		"/version": `{"gitVersion":"v1.33.1+k3s1"}`,
		"/api":     `{"kind":"APIVersions","versions":["v1"]}`,
		"/apis": `{"kind":"APIGroupList","apiVersion":"v1","groups":[{"name":"metrics.k8s.io","versions":[{"groupVersion":"metrics.k8s.io/v1beta1","version":"v1beta1"}]},
			{"name":"apps","versions":[{"groupVersion":"apps/v1","version":"v1"}]}]}`,
		"/apis/networking.k8s.io/v1/ingressclasses": k3sNginx,
		"/api/v1/nodes": `{"kind":"NodeList","apiVersion":"v1","items":[{"apiVersion":"v1","kind":"Node","metadata":{"name":"node-1","annotations":{"flannel.alpha.coreos.com/public-ip":"192.0.2.1","k3s.io/hostname":"node-1","plain":"x"}}}]}`,
	})
	if got.Version != "v1.33.1+k3s1" || !slices.Equal(got.APIGroups, []string{"apps", "metrics.k8s.io"}) || !slices.Equal(got.NodeAnnotations, []string{"flannel.alpha.coreos.com", "k3s.io"}) {
		t.Errorf("%+v", got)
	}
	want := []cluster.EnvironmentClass{{Name: "nginx", Controller: "k8s.io/ingress-nginx", Default: true}, {Name: "traefik", Controller: "traefik.io/ingress-controller"}}
	if !slices.Equal(got.IngressClasses, want) {
		t.Errorf("入口：%+v", got.IngressClasses)
	}
	if len(got.GatewayClasses) != 0 || len(got.Unread) != 0 {
		t.Errorf("没装 Gateway API 不算没读到：%+v", got)
	}
}

// 没有权限的那一样写明没读到，别的照给
func TestReadEnvironment_Forbidden(t *testing.T) {
	got := environmentFrom(t, map[string]string{
		"/version": `{"gitVersion":"v1.32.0"}`, "/api": `{"kind":"APIVersions","versions":["v1"]}`, "/apis": `{"kind":"APIGroupList","apiVersion":"v1","groups":[]}`,
		"/apis/networking.k8s.io/v1/ingressclasses": "forbidden", "/apis/gateway.networking.k8s.io/v1/gatewayclasses": "forbidden", "/api/v1/nodes": `{"kind":"NodeList","apiVersion":"v1","items":[]}`,
	})
	if !slices.Equal(got.Unread, []string{cluster.EnvironmentIngressClasses, cluster.EnvironmentGatewayClasses}) || got.Version != "v1.32.0" {
		t.Errorf("%+v", got)
	}
}
