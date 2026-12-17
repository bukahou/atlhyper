package aiops

import (
	"slices"
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func TestServiceKey_NoEnvSameAsBefore(t *testing.T) {
	if got, want := ServiceKey("shop", "checkout", ""), EntityKey("shop", "service", "checkout"); got != want {
		t.Fatalf("环境为空 = %q，应与以前的键 %q 相同", got, want)
	}
	if got := ServiceKey("shop", "checkout", "dev"); got != "shop/service/checkout@dev" {
		t.Fatalf("带环境 = %q", got)
	}
}

func TestParseServiceKey(t *testing.T) {
	for _, id := range []ServiceID{
		{"shop", "checkout", ""},
		{"shop", "checkout", "dev"},
		{"", "batch", "prod"},
		{"shop", "a/b", "team/x"},
		{"shop", "user@host", ""},
	} {
		got, ok := ParseServiceKey(id.Key())
		if !ok || got != id {
			t.Errorf("%+v → %q → %+v ok=%v", id, id.Key(), got, ok)
		}
		ns, typ, name := SplitEntityKey(id.Key())
		if ns != id.Namespace || typ != "service" || name != id.Name {
			t.Errorf("SplitEntityKey(%q) = (%q,%q,%q)，名称应是服务名本身", id.Key(), ns, typ, name)
		}
	}
	if _, ok := ParseServiceKey("shop/pod/api-1"); ok {
		t.Error("Pod 的键不是服务实体键")
	}
}

func TestServiceKeyAliases(t *testing.T) {
	if got := ServiceKeyAliases("shop/service/checkout@dev"); !slices.Equal(got, []string{"shop/service/checkout@dev", "shop/service/checkout"}) {
		t.Errorf("带环境 = %v", got)
	}
	if got := ServiceKeyAliases("shop/service/checkout"); !slices.Equal(got, []string{"shop/service/checkout"}) {
		t.Errorf("没带环境 = %v", got)
	}
	if got := ServiceKeyAliases("shop/pod/x"); !slices.Equal(got, []string{"shop/pod/x"}) {
		t.Errorf("Pod = %v", got)
	}
}

func TestServiceKeyIndex_Resolve(t *testing.T) {
	idx := NewServiceKeyIndex([]apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"},
		{Namespace: "shop", Name: "gateway", Environment: "dev", K8sNamespace: "shop-dev"},
		{Namespace: "shop", Name: "gateway", Environment: "prod", K8sNamespace: "shop-prod"},
		{Namespace: "ops", Name: "legacy"},
	})
	if got := idx.Key("shop", "checkout"); got != "shop/service/checkout@dev" {
		t.Errorf("只有一个环境 = %q", got)
	}
	if got := idx.Key("shop", "gateway"); got != "shop/service/gateway" {
		t.Errorf("几个环境认不准时退回不带环境 = %q", got)
	}
	if got := idx.ResolveAt("shop", "gateway", "shop-prod").Key(); got != "shop/service/gateway@prod" {
		t.Errorf("按 K8s 落点认 = %q", got)
	}
	if got := idx.Key("ops", "legacy"); got != "ops/service/legacy" {
		t.Errorf("没报环境 = %q", got)
	}
	if got := idx.Key("ops", "unknown"); got != "ops/service/unknown" {
		t.Errorf("这一轮没见过 = %q", got)
	}
	var nilIdx *ServiceKeyIndex
	if got := nilIdx.Key("shop", "checkout"); got != "shop/service/checkout" {
		t.Errorf("nil 索引 = %q", got)
	}
}

// 成员的键带环境时只认那个环境的节点；不带环境的（换键之前开的事件、旧版 Agent）认这个服务名的所有环境
func TestServiceNodeIDSet(t *testing.T) {
	s := ServiceNodeIDSet{}
	s.AddKey("shop/service/gateway@dev")
	s.AddKey("ops/service/legacy")
	s.AddKey("shop/pod/x")
	for id, want := range map[string]bool{
		"shop/gateway@dev":  true,
		"shop/gateway@prod": false,
		"shop/gateway":      false,
		"ops/legacy":        true,
		"ops/legacy@dev":    true,
		"shop/x":            false,
	} {
		if got := s.Has(id); got != want {
			t.Errorf("Has(%q) = %v，want %v", id, got, want)
		}
	}
}

// 这一轮不在服务清单里的服务按主控记下的环境认；在清单里的以清单为准（记下的旧环境不掺进来）
func TestServiceKeyIndexOf_KnownEnvs(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Namespace: "shop", Name: "gateway", Environment: "dev"}},
		KnownServiceEnvs: []apm.KnownServiceEnv{
			{Namespace: "shop", Name: "gateway", Environment: "", K8sNamespace: "shop"},
			{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop"},
		},
	}
	idx := ServiceKeyIndexOf(otel)
	if got := idx.Key("shop", "gateway"); got != "shop/service/gateway@dev" {
		t.Errorf("清单里的以清单为准：%q", got)
	}
	if got := idx.Key("shop", "checkout"); got != "shop/service/checkout@dev" {
		t.Errorf("闲下来的按记下的：%q", got)
	}
	if got := ServiceKeyIndexOf(nil).Key("shop", "checkout"); got != "shop/service/checkout" {
		t.Errorf("没有 OTel：%q", got)
	}
}

func TestEntityLabel(t *testing.T) {
	cases := []struct{ key, name, env string }{
		{ServiceKey("shop", "gateway", "prod"), "gateway", "prod"},
		{ServiceKey("shop", "check@out", ""), "check@out", ""},
		{"shop/service/gateway", "gateway", ""},
		{"shop/deployment/gateway", "gateway", ""},
		{"_cluster/node/node-a", "node-a", ""},
		{"_cluster/host/shop.example.com", "shop.example.com", ""},
		{"odd", "odd", ""},
	}
	for _, c := range cases {
		name, env := EntityLabel(c.key)
		if name != c.name || env != c.env {
			t.Errorf("EntityLabel(%q) = %q, %q；要 %q, %q", c.key, name, env, c.name, c.env)
		}
	}
	path := []LinkPathStep{{EntityKey: ServiceKey("shop", "gateway", "dev")}, {EntityKey: "shop/pod/gateway-1", Edge: "selects"}}
	LabelPath(path)
	if path[0].Name != "gateway" || path[0].Environment != "dev" || path[1].Name != "gateway-1" || path[1].Environment != "" {
		t.Errorf("LabelPath = %+v", path)
	}
}
