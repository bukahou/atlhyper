package serviceidentity

import (
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func traced(k8sNamespace, namespace, name, env string) Seen {
	return Seen{K8sNamespace: k8sNamespace, Namespace: namespace, Name: name, Environment: env, Traced: true}
}

func k8sOnly(namespace, name string) Seen {
	return Seen{K8sNamespace: namespace, Namespace: namespace, Name: name}
}

// what 应用/短名字@环境组；没有写环境的带 ?
func what(v model.ServiceIdentityView) string {
	mark := ""
	if v.Unlabeled {
		mark = "?"
	}
	return fmt.Sprintf("%s/%s@%s%s", v.App, v.Short, v.EnvGroup, mark)
}

func TestIdentities_AppAndShortName(t *testing.T) {
	cases := []struct {
		name string
		seen []Seen
		want []string
	}{
		{"同一个服务的正式与开发：去掉大家都有的开头与环境结尾",
			[]Seen{traced("shop", "shop", "shop-gateway", "production"), traced("shop", "shop", "shop-media", "production"), traced("shop-dev", "shop-dev", "shop-gateway-dev", "dev")},
			[]string{"shop/gateway@production", "shop/media@production", "shop/gateway@dev"}},
		{"没有写环境：看命名空间的结尾，不带的算正式",
			[]Seen{traced("haro", "haro", "haro-server", ""), traced("blog-dev", "blog-dev", "blog-api", "")},
			[]string{"haro/haro-server@production?", "blog/blog-api@dev?"}},
		{"一个应用只有一个服务：不去开头", []Seen{traced("bots", "bots", "bots-server", "production")}, []string{"bots/bots-server@production"}},
		{"service.namespace 写的是仓库名：应用按 K8s 命名空间", []Seen{traced("petclinic", "spring-samples", "petclinic", "dev")}, []string{"petclinic/petclinic@dev"}},
		{"一个 K8s 命名空间里放着几个应用：按服务自己写的",
			[]Seen{traced("apps", "shop", "api", "production"), traced("apps", "billing", "api", "production")},
			[]string{"shop/api@production", "billing/api@production"}},
		{"K8s 命名空间只是环境名、default：按服务自己写的，都没有就没有应用",
			[]Seen{traced("production", "shop", "api", "production"), traced("default", "default", "cart", ""), traced("staging", "staging", "cart", "")},
			[]string{"shop/api@production", "/cart@production?", "/cart@staging?"}},
		{"环境写在命名空间开头", []Seen{traced("dev-shop", "dev-shop", "api", "dev")}, []string{"shop/api@dev"}},
		{"去完是空的用完整名字",
			[]Seen{traced("shop", "shop", "shop", "production"), traced("shop", "shop", "shop-api", "production")},
			[]string{"shop/shop@production", "shop/api@production"}},
		{"去完重名的都用完整名字",
			[]Seen{traced("shop", "shop", "shop-api", "production"), traced("shop", "shop", "api", "production"), traced("shop", "shop", "cart", "production")},
			[]string{"shop/shop-api@production", "shop/api@production", "shop/cart@production"}},
		{"整截才算开头", []Seen{traced("s", "s", "shopping-cart", "production"), traced("s", "s", "shop-api", "production")}, []string{"s/shopping-cart@production", "s/shop-api@production"}},
		{"没有链路数据的跟着应用的开头去，自己不影响开头",
			[]Seen{traced("shop", "shop", "shop-gateway", "production"), traced("shop", "shop", "shop-media", "production"), k8sOnly("shop", "shop-web"), k8sOnly("shop", "redis")},
			[]string{"shop/gateway@production", "shop/media@production", "shop/web@production", "shop/redis@production"}},
		{"外面的机器上的同名应用是另一个", []Seen{traced("", "_outside.shop", "shop-api", "production"), traced("shop", "shop", "shop-api", "production")},
			[]string{"shop/shop-api@production", "shop/shop-api@production"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i, v := range Identities(c.seen, nil) {
				if got := what(v); got != c.want[i] {
					t.Errorf("%s/%s：%s，want %s", c.seen[i].Namespace, c.seen[i].Name, got, c.want[i])
				}
			}
		})
	}
}

func TestIdentities_SharedShortName(t *testing.T) {
	out := Identities([]Seen{
		traced("shop", "shop", "shop-api", "production"), traced("shop", "shop", "shop-cart", "production"),
		traced("billing", "billing", "billing-api", "production"), traced("billing", "billing", "billing-worker", "production"),
		traced("blog-dev", "blog-dev", "cart", "dev"), // 另一组环境里的不算
	}, nil)
	for i, want := range []bool{true, false, true, false, false} {
		if out[i].Shared != want {
			t.Errorf("%s 与别的应用重名 = %v，want %v", out[i].Name, out[i].Shared, want)
		}
	}
}

func TestIdentities_ColorOnlyWithCompany(t *testing.T) {
	seen := []Seen{
		traced("shop", "shop", "shop-gateway", "production"), traced("shop", "shop", "shop-media", "production"), traced("shop-dev", "shop-dev", "shop-gateway-dev", "dev"),
		traced("solo", "solo", "solo-api", "production"), traced("solo-dev", "solo-dev", "solo-api-dev", "dev"), k8sOnly("shop", "shop-web"),
	}
	colors := map[ColorKey]int{{"shop", "shop-gateway"}: 1, {"shop", "shop-media"}: 2, {"solo", "solo-api"}: 1, {"shop", "shop-web"}: 3}
	for i, want := range []int{1, 2, 1, 0, 0, 0} {
		v := Identities(seen, colors)[i]
		if v.Color != want {
			t.Errorf("%s 是第 %d 种颜色，want %d", v.Name, v.Color, want)
		}
	}
	if got := Identities(seen, colors)[1].Initial; got != "M" {
		t.Errorf("图标里的字是 %q，want M（短名字的头一个）", got)
	}
}

func TestEnvIndex_OfHosts(t *testing.T) {
	x := NewEnvIndex([]Seen{traced("shop", "shop", "shop-api", "staging"), traced("bots", "bots", "bots-server", "")})
	got := x.OfHosts([]cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/web", "bots/bots-server"}}, {Host: "bots.example.com", Backends: []string{"bots/bots-server"}}, {Host: "none.example.com"}})
	if want := "map[bots.example.com:production shop.example.com:staging]"; fmt.Sprint(got) != want {
		t.Errorf("%v\nwant %s", got, want)
	}
}

func TestEnvironmentGroups(t *testing.T) {
	got := EnvironmentGroups([]Seen{
		traced("shop-dev", "shop-dev", "a", "dev"), traced("shop-dev", "shop-dev", "b", "development"), traced("next", "next", "c", "next"),
		traced("haro", "haro", "haro-server", ""), traced("shop", "shop", "a", "prod"), k8sOnly("kube-system", "dns"),
	})
	want := "[{production [ prod] 2 0} {dev [dev development] 2 0} {next [next] 1 0}]"
	if fmt.Sprint(got) != want {
		t.Errorf("环境 %v\nwant %s", got, want)
	}
}

// 开发里有链路、正式里只有日志的同一个服务：正式里的那个也是短名字、同一种颜色；哪里都没有链路的仍是灰的
func TestDirectory_LogsOnlyHere(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	app := func(k8sNamespace, name, env string) apm.APMService {
		return apm.APMService{Namespace: "shop", Name: name, Environment: env, K8sNamespace: k8sNamespace, RPS: 1}
	}
	snap.OTel.APMServices = []apm.APMService{app("shop", "shop-gateway", "production"), app("shop-dev", "shop-gateway", "dev"), app("shop-dev", "shop-admin", "dev")}
	for _, name := range []string{"shop-gateway", "shop-admin", "shop-docs"} {
		s := cluster.Service{Selector: map[string]string{"app": name}}
		s.Summary.Namespace, s.Summary.Name = "shop", name
		snap.Services = append(snap.Services, s)
	}
	worker := cluster.Deployment{}
	worker.Summary.Namespace, worker.Summary.Name = "shop", "shop-worker" // 没有 K8s Service，日志是从它的输出里收的
	gateway := cluster.Deployment{}
	gateway.Summary.Namespace, gateway.Summary.Name = "shop", "shop-gateway"
	snap.Deployments = []cluster.Deployment{worker, gateway}
	colors := map[ColorKey]int{{"shop", "shop-gateway"}: 1, {"shop", "shop-admin"}: 4}
	got := map[string]int{}
	for _, v := range Directory(snap, colors).Services {
		got[v.Name+" "+what(v)]++
		if want := map[string]int{"gateway": 1, "admin": 4}[v.Short]; v.Color != want {
			t.Errorf("%s 是第 %d 种颜色，应为 %d", what(v), v.Color, want)
		}
	}
	for _, want := range []string{"shop-admin shop/admin@dev", "shop-admin shop/admin@production", "shop-docs shop/docs@production", "shop-worker shop/worker@production"} {
		if got[want] != 1 {
			t.Errorf("没有（或不止一个）%s：%v", want, got)
		}
	}
	if len(got) != 6 {
		t.Errorf("同一个服务只列一次：%v", got)
	}
}
