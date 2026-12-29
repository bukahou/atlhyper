package k8s

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/cluster"
)

func service(namespace, name string, ports ...cluster.ServicePort) cluster.Service {
	s := cluster.Service{Ports: ports}
	s.Summary.Namespace, s.Summary.Name = namespace, name
	return s
}

func ingressTo(namespace string, backends ...cluster.IngressServiceBackend) cluster.Ingress {
	ing := cluster.Ingress{}
	ing.Summary.Namespace = namespace
	rule := cluster.IngressRule{Host: "shop.example.com"}
	for _, b := range backends {
		rule.Paths = append(rule.Paths, cluster.IngressPath{Path: "/", Backend: &cluster.IngressBackend{Service: &b}})
	}
	ing.Spec.Rules = []cluster.IngressRule{rule}
	return ing
}

func to(namespace, name, port string) ingressRouteService {
	return ingressRouteService{namespace: namespace, name: name, port: port}
}

// 各个版本、各种路由在指标里的写法都对得回服务。带摘要的几个取自 Traefik 自己的测试（v3.8.1）
func TestTraefikNames(t *testing.T) {
	names := newTraefikNames(
		[]cluster.Service{
			service("shop", "checkout", cluster.ServicePort{Name: "http", Port: 8080}),
			service("shop", "cart-api", cluster.ServicePort{Name: "http", Port: 80}, cluster.ServicePort{Name: "grpc", Port: 9000}),
			service("default", "whoami", cluster.ServicePort{Port: 80}),
			// 拼出来一样的两对：shop-a + b 与 shop + a-b；前一对没有路由指着，后一对有
			service("shop-a", "b", cluster.ServicePort{Port: 80}), service("shop", "a-b", cluster.ServicePort{Port: 80}),
			service("ops-x", "y", cluster.ServicePort{Port: 80}), service("ops", "x-y", cluster.ServicePort{Port: 80}),
		},
		[]cluster.Ingress{
			ingressTo("ops", cluster.IngressServiceBackend{Name: "x-y", PortNumber: 80}),
			{Summary: cluster.IngressSummary{Namespace: "web"}, Spec: cluster.IngressSpec{DefaultBackend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "landing", PortNumber: 80}}}},
		},
		[]ingressRoute{
			{namespace: "default", name: "test.route", rules: []ingressRouteRule{{match: "Host(`foo.com`) && PathPrefix(`/bar`)", services: []ingressRouteService{to("default", "whoami", "80")}}}},
			{namespace: "shop", name: "split", rules: []ingressRouteRule{{match: "Host(`shop.example.com`)", services: []ingressRouteService{to("shop", "checkout", "8080"), to("shop", "cart-api", "http")}}}},
			{namespace: "shop", name: "two", rules: []ingressRouteRule{
				{match: "Host(`a.example.com`)", services: []ingressRouteService{to("shop", "checkout", "8080")}},
				{match: "Host(`b.example.com`)", services: []ingressRouteService{to("shop", "cart-api", "80")}}}},
		},
		[]httpRouteBackends{{namespace: "default", name: "http-app-1", backends: []indexedBackend{{namespace: "default", name: "whoami", index: 0}, {namespace: "shop", name: "cart-api", index: 1}}}},
	)
	for name, want := range map[string]string{ // 空 = 认不出
		"shop-checkout-8080@kubernetes":                         "shop/checkout",
		"shop-checkout-http@kubernetes":                         "shop/checkout",
		"shop-cart-api-80@kubernetesingressnginx":               "shop/cart-api",
		"default-backend@kubernetes":                            "web/landing",
		"ops-x-y-80@kubernetes":                                 "ops/x-y", // 两个服务都拼得出，路由里写着的是这一个
		"shop-a-b-80@kubernetes":                                "",        // 两个服务都拼得出，没有路由说得清
		"shop-gone-80@kubernetes":                               "",
		"default-test-route-6b204d94623b3df4370c@kubernetescrd": "default/whoami",
		"default-test-route-00112233445566778899@kubernetescrd": "default/whoami", // 规则改过，它只转给这一个
		"shop-two-00112233445566778899@kubernetescrd":           "",               // 规则改过，它转给两个
		"shop-cart-api-http@kubernetescrd":                      "shop/cart-api",
		"shop-checkout@kubernetescrd":                           "shop/checkout", // 没写端口的
		"default_test.route_0_lb@kubernetescrd":                 "default/whoami",
		"shop_split_0_wrr_1_shop_cart-api_http@kubernetescrd":   "shop/cart-api",
		"shop-checkout-8080@kubernetesgateway":                  "shop/checkout",
		"shop-checkout-http-8080@kubernetesgateway":             "shop/checkout",
		"httproute-default-http-app-1-gw-default-my-gateway-ep-web-0-2944dbefe4493e703281-svc-default-whoami-0@kubernetesgateway":  "default/whoami",
		"httproute-default-http-app-1-gw-default-my-gateway-ep-web-0-2944dbefe4493e703281-svc-shop-cart-api-1@kubernetesgateway":   "shop/cart-api",
		"httproute-default-http-app-1-gw-default-my-gateway-ep-web-0-2944dbefe4493e703281-svc-default-whoami-1@kubernetesgateway":  "",
		"httproute-default-http-app-10-gw-default-my-gateway-ep-web-0-2944dbefe4493e703281-svc-default-whoami-0@kubernetesgateway": "",
		"legacy@file": "", "shop-checkout-8080": "", "": "",
	} {
		got, ok := names.ServiceOf(name)
		if got != want && ok || ok != (want != "") {
			t.Errorf("%s 对到 %q（%v），要 %q", name, got, ok, want)
		}
	}
}

type mapNames map[string]string

func (m mapNames) ServiceOf(name string) (string, bool) { key, ok := m[name]; return key, ok }

// 对出来过的记着：服务删掉之后，库里最近几天的数照样归到它；读失败时用上一次的，一次都没读到过才报错
func TestBackendNameSource_Remembers(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	current, reads := mapNames{"a": "shop/a"}, 0
	var fail error
	s := newBackendNameSource(func(context.Context) (repository.BackendNames, error) {
		reads++
		return current, fail
	})
	s.now = func() time.Time { return now }
	fail = errors.New("timeout")
	if _, err := s.BackendNames(context.Background()); err == nil {
		t.Fatal("一次都没读到过，要报错")
	}
	fail = nil
	find := func(name string) string {
		t.Helper()
		names, err := s.BackendNames(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		key, _ := names.ServiceOf(name)
		return key
	}
	if find("a") != "shop/a" || find("b") != "" || reads != 2 {
		t.Fatalf("短时间里只读一次，读了 %d 次", reads)
	}
	now, current = now.Add(backendNamesFor), mapNames{"b": "shop/b"}
	if find("b") != "shop/b" || find("a") != "shop/a" {
		t.Error("删掉的照样认得，新的也认得")
	}
	now, fail = now.Add(backendNamesFor), errors.New("timeout")
	if find("b") != "shop/b" {
		t.Error("读失败时用上一次的")
	}
}
