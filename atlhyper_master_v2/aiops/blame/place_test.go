package blame

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

func placeOf(ns, service, env, system, db string, addresses ...string) Place {
	p, _ := PlaceOf(&apm.CallMinutes{ClientCallKey: apm.ClientCallKey{Namespace: ns, K8sNamespace: ns, Service: service, Environment: env, DBSystem: system, DBName: db}, Addresses: addresses})
	return p
}

// 是不是同一处：种类、库名、地址都一样；地址的几种写法归一
func TestPlaceOf_Same(t *testing.T) {
	base := placeOf("shop", "orders", "prod", "mysql", "orders", "db.data.svc")
	for name, c := range map[string]struct {
		other Place
		same  bool
	}{
		"别的命名空间、同一个地址":     {placeOf("pay", "billing", "prod", "mysql", "orders", "db.data.svc"), true},
		"写了集群的完整域名":        {placeOf("pay", "billing", "prod", "mysql", "orders", "DB.data.svc.cluster.local."), true},
		"地址里带了端口":          {placeOf("pay", "billing", "prod", "mysql", "orders", "db.data.svc:3306"), true},
		"只写了名字与命名空间":       {placeOf("pay", "billing", "prod", "mysql", "orders", "db.data"), true},
		"同一个命名空间里只写了名字":    {placeOf("data", "loader", "prod", "mysql", "orders", "db"), true},
		"别的命名空间里只写了名字":     {placeOf("pay", "billing", "prod", "mysql", "orders", "db"), false},
		"预发那一套":            {placeOf("shop", "orders", "staging", "mysql", "orders", "db.staging.svc"), false},
		"同一个地址上的另一个库":      {placeOf("shop", "orders", "prod", "mysql", "reports", "db.data.svc"), false},
		"没报地址的说不准是不是它":     {placeOf("shop", "orders", "prod", "mysql", "orders"), false},
		"还调着另一个地址，说不准是哪一个": {placeOf("shop", "orders", "prod", "mysql", "orders", "db.data.svc", "db-read.data.svc"), false},
	} {
		if got := c.other == base; got != c.same {
			t.Errorf("%s：该 %v，得 %+v 与 %+v", name, c.same, base, c.other)
		}
	}
}

// 没有地址、地址只在自己这里有意思的：只在说得准的范围里算同一处
func TestPlaceOf_NoAddress(t *testing.T) {
	for name, c := range map[string]struct {
		a, b Place
		same bool
	}{
		"同一个命名空间、同一个环境":  {placeOf("shop", "orders", "prod", "redis", ""), placeOf("shop", "cart", "prod", "redis", ""), true},
		"两个命名空间":         {placeOf("shop", "orders", "prod", "redis", ""), placeOf("pay", "billing", "prod", "redis", ""), false},
		"两个环境":           {placeOf("shop", "orders", "prod", "redis", ""), placeOf("shop", "orders", "staging", "redis", ""), false},
		"都写本机：是各自的":      {placeOf("shop", "orders", "prod", "redis", "", "localhost"), placeOf("shop", "cart", "prod", "redis", "", "127.0.0.1:6379"), false},
		"不在 K8s 里、只写了名字": {placeOf("", "orders", "prod", "redis", "", "cache"), placeOf("", "orders", "staging", "redis", "", "cache"), false},
		"调的地址太多，说不准":     {placeOf("shop", "orders", "prod", "redis", "", "1", "2", "3", "4", "5", "6", "7", "8", "9"), placeOf("pay", "cart", "prod", "redis", "", "1", "2", "3", "4", "5", "6", "7", "8", "9"), false},
	} {
		if got := c.a == c.b; got != c.same {
			t.Errorf("%s：该 %v，得 %+v 与 %+v", name, c.same, c.a, c.b)
		}
	}
	// 命名空间没有时按服务自己写的命名空间与环境
	outside := &apm.CallMinutes{ClientCallKey: apm.ClientCallKey{Namespace: "shop", Service: "orders", Environment: "prod", DBSystem: "redis"}}
	if p, ok := PlaceOf(outside); !ok || p != placeOf("shop", "cart", "prod", "redis", "") {
		t.Errorf("得 %+v %v", p, ok)
	}
}

// 进程里的库不是别处：它慢就是这个服务自己慢；开成服务、有地址的照认
func TestPlaceOf_Embedded(t *testing.T) {
	for _, system := range []string{"h2", "h2database", "hsqldb", "derby", "sqlite"} {
		if p, ok := PlaceOf(&apm.CallMinutes{ClientCallKey: apm.ClientCallKey{Namespace: "shop", Service: "orders", DBSystem: system, DBName: "main"}}); ok {
			t.Errorf("%s 也算：%+v", system, p)
		}
	}
	if _, ok := PlaceOf(&apm.CallMinutes{ClientCallKey: apm.ClientCallKey{Namespace: "shop", Service: "orders", DBSystem: "h2", DBName: "main"}, Addresses: []string{"h2.data.svc"}}); !ok {
		t.Error("有地址的该算")
	}
}

// 给人看的：没有库名、同名的不止一处时写出地址
func TestAddressToSay(t *testing.T) {
	prod, staging := placeOf("shop", "orders", "prod", "mysql", "orders", "db.data.svc"), placeOf("shop", "orders", "prod", "mysql", "orders", "db.staging.svc")
	redis := placeOf("shop", "orders", "prod", "redis", "", "cache.shop.svc")
	for name, c := range map[string]struct {
		of   Place
		all  []Place
		want string
	}{
		"名字只有一处":    {prod, []Place{prod, redis}, ""},
		"同名的有两处":    {prod, []Place{prod, staging}, "db.data"},
		"没有库名":      {redis, []Place{prod, redis}, "cache.shop"},
		"没有库名也没报地址": {placeOf("shop", "orders", "prod", "redis", ""), nil, ""},
	} {
		if got := c.of.addressToSay(c.all); got != c.want {
			t.Errorf("%s：该 %q，得 %q", name, c.want, got)
		}
	}
	if redis.Name != "redis" || prod.Name != "mysql:orders" {
		t.Errorf("名字：%q %q", redis.Name, prod.Name)
	}
}

// 拓扑把库名相同的画成一个节点：按各服务自己调的地址分开；旧版 Station 没有每分钟的数，按没报地址的认
func TestDatabases_CalledBy(t *testing.T) {
	call := func(ns, service, system, db string, addresses ...string) apm.CallMinutes {
		return apm.CallMinutes{ClientCallKey: apm.ClientCallKey{Namespace: ns, K8sNamespace: ns, Service: service, Environment: "prod", DBSystem: system, DBName: db}, Addresses: addresses}
	}
	d := DatabasesOf(&apm.Topology{CallMinutes: []apm.CallMinutes{
		call("shop", "cart", "redis", "", "redis.shop.svc"), call("pay", "billing", "redis", "", "redis.pay.svc"), call("shop", "cart", "h2", "main"),
	}})
	one := func(ns, service, db string) Place {
		if list := d.CalledBy(apm.ServiceNodeID(ns, service, "prod"), db); len(list) == 1 {
			return list[0]
		}
		return Place{}
	}
	if a, b := one("shop", "cart", "redis:"), one("pay", "billing", "redis:"); a == b || d.AddressToSay(a) != "redis.shop" {
		t.Errorf("各用各的：%+v 与 %+v", a, b)
	}
	if list := d.CalledBy(apm.ServiceNodeID("shop", "cart", "prod"), "h2:main"); len(list) != 0 {
		t.Errorf("进程里的库：%+v", list)
	}
	d = DatabasesOf(&apm.Topology{})
	if a, b, c := one("shop", "cart", "mysql:orders"), one("shop", "catalog", "mysql:orders"), one("pay", "billing", "mysql:orders"); a.Name != "mysql:orders" || a != b || a == c {
		t.Errorf("旧版：%+v、%+v、%+v", a, b, c)
	}
}
