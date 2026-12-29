package k8s

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"k8s.io/client-go/rest"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/cluster"
)

func TestHostsInRule(t *testing.T) {
	for rule, want := range map[string][]string{
		"Host(`shop.example.com`)":                                              {"shop.example.com"},
		"Host(`Shop.Example.com`) && PathPrefix(`/api`)":                        {"shop.example.com"},
		"Host(`a.example.com`) || (Host(`b.example.com`) && !Path(`/metrics`))": {"a.example.com", "b.example.com"},
		`Host("a.example.com", "b.example.com")`:                                {"a.example.com", "b.example.com"}, // 2.x 的写法
		"HostHeader(`a.example.com`)":                                           {"a.example.com"},
		"PathPrefix(`/`) && !Host(`internal.example.com`)":                      nil,
		"!(Host(`a.example.com`) || Host(`b.example.com`))":                     nil,
		"HostRegexp(`^.+\\.example\\.com$`)":                                    nil,
		"Header(`X-Host`, `a.example.com`)":                                     nil,
		"Host(`a.example.com`) && Host(`a.example.com`)":                        {"a.example.com"},
		"Host(`a.example.com`":                                                  nil, // 写坏了的规则 Traefik 自己也不认
		"":                                                                      nil,
	} {
		if got := hostsInRule(rule); !slices.Equal(got, want) {
			t.Errorf("%s：%v，要 %v", rule, got, want)
		}
	}
}

const traefikRoutes = `{"kind":"IngressRouteList","apiVersion":"traefik.io/v1alpha1","items":[
	{"apiVersion":"traefik.io/v1alpha1","kind":"IngressRoute","metadata":{"name":"web","namespace":"shop"},"spec":{"entryPoints":["web"],"routes":[
		{"kind":"Rule","match":"Host(` + "`shop.example.com`" + `) && PathPrefix(` + "`/api`" + `)","services":[{"name":"api","port":8080}]},
		{"kind":"Rule","match":"Host(` + "`shop.example.com`" + `)","services":[{"name":"front","port":"http"},{"name":"front-canary","namespace":"beta","port":80}]}]}},
	{"apiVersion":"traefik.io/v1alpha1","kind":"IngressRoute","metadata":{"name":"secure","namespace":"shop"},"spec":{"entryPoints":["websecure"],"tls":{},"routes":[
		{"kind":"Rule","match":"Host(` + "`pay.example.com`" + `)","services":[{"name":"weighted","kind":"TraefikService"}]},
		{"kind":"Rule","match":"PathPrefix(` + "`/ping`" + `)","services":[{"name":"ping","port":80}]}]}}]}`

type restClient struct {
	sdk.K8sClient
	host string
}

func (c restClient) RestConfig() *rest.Config { return &rest.Config{Host: c.host} }

type noIngresses struct{}

func (noIngresses) List(context.Context, string, model.ListOptions) ([]cluster.Ingress, error) {
	return nil, nil
}
func (noIngresses) Get(context.Context, string, string) (*cluster.Ingress, error) { return nil, nil }

type someServices []cluster.Service

func (s someServices) List(context.Context, string, model.ListOptions) ([]cluster.Service, error) {
	return s, nil
}
func (someServices) Get(context.Context, string, string) (*cluster.Service, error) { return nil, nil }

// routesFrom 对着一个假的 K8s 接口建路由仓库；asked 记着各个路径问过几次
func routesFrom(t *testing.T, answers map[string]string) (*routeRepository, map[string]int) {
	t.Helper()
	asked := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked[r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		body, ok := answers[r.URL.Path]
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			body = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`
		case body == "forbidden":
			w.WriteHeader(http.StatusForbidden)
			body = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`
		case body == "broken":
			w.WriteHeader(http.StatusInternalServerError)
			body = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"InternalError","code":500}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	services := someServices{service("shop", "api", cluster.ServicePort{Port: 8080}), service("beta", "front-canary", cluster.ServicePort{Port: 80})}
	return NewRouteRepository(restClient{host: server.URL}, noIngresses{}, services).(*routeRepository), asked
}

const (
	newRoutes = "/apis/traefik.io/v1alpha1/ingressroutes"
	oldRoutes = "/apis/traefik.containo.us/v1alpha1/ingressroutes"
)

// 域名、后端、是不是只有不加密的入口，与标准的路由一起进映射与探测；后端名也对得回来
func TestIngressRoute_JoinsTheOtherRoutes(t *testing.T) {
	r, _ := routesFrom(t, map[string]string{newRoutes: traefikRoutes})
	hosts, err := r.GetHostBackends(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || !slices.Equal(hosts["shop.example.com"], []string{"beta/front-canary", "shop/api", "shop/front"}) || len(hosts["pay.example.com"]) != 0 {
		t.Errorf("%v", hosts)
	}
	plain, err := r.ProbeHosts(context.Background())
	if err != nil || !plain["shop.example.com"] || plain["pay.example.com"] {
		t.Errorf("只有不加密入口的：%v %v", plain, err)
	}
	names, err := r.BackendNames(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		joined("shop", "web", digest("Host(`shop.example.com`) && PathPrefix(`/api`)")) + "@kubernetescrd": "shop/api",
		"beta-front-canary-80@kubernetescrd": "beta/front-canary", "shop-front-http@kubernetescrd": "shop/front",
	} {
		if got, ok := names.ServiceOf(name); !ok || got != want {
			t.Errorf("%s 对到 %q，要 %q", name, got, want)
		}
	}
}

// 旧的接口组也读；没装的、没有权限的不报错，也不每一轮都去问；别的错误照报（少一批域名的路由不能交出去）
func TestIngressRoute_NotInstalled(t *testing.T) {
	r, asked := routesFrom(t, map[string]string{oldRoutes: traefikRoutes})
	for range 3 {
		if hosts, err := r.GetHostBackends(context.Background()); err != nil || len(hosts) != 2 {
			t.Fatalf("%v %v", hosts, err)
		}
	}
	if asked[newRoutes] != 1 || asked[oldRoutes] != 3 {
		t.Errorf("没装的那一组问一次，装着的每次都读：%v", asked)
	}
	r.ingressRoutes.now = func() time.Time { return time.Now().Add(absentFor) }
	if _, err := r.GetHostBackends(context.Background()); err != nil || asked[newRoutes] != 2 {
		t.Errorf("过一阵再问一次（后来装上了）：%v %v", asked, err)
	}

	r, _ = routesFrom(t, map[string]string{newRoutes: "forbidden", oldRoutes: "forbidden"})
	if hosts, err := r.GetHostBackends(context.Background()); err != nil || len(hosts) != 0 {
		t.Errorf("没有读权限：%v %v", hosts, err)
	}
	r, _ = routesFrom(t, map[string]string{newRoutes: "broken"})
	if _, err := r.GetHostBackends(context.Background()); err == nil {
		t.Error("读失败要报错，调用方沿用上一次")
	}
}
