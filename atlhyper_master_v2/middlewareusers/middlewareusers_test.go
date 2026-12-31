package middlewareusers

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

func pod(namespace, name, ip string) cluster.Pod {
	return cluster.Pod{Summary: cluster.PodSummary{Namespace: namespace, Name: name}, Status: cluster.PodStatus{PodIP: ip}}
}

// svc ports 写成「对外的端口」或「对外的端口:NodePort」
func svc(namespace, name, clusterIP, external string, ports []string, pods ...string) cluster.Service {
	s := cluster.Service{Summary: cluster.ServiceSummary{Namespace: namespace, Name: name, ClusterIP: clusterIP}, Backends: &cluster.ServiceBackends{}}
	if external != "" {
		s.Network.LoadBalancerIngress = []string{external}
	}
	for _, one := range ports {
		var p cluster.ServicePort
		fmt.Sscanf(strings.Replace(one, ":", " ", 1), "%d %d", &p.Port, &p.NodePort)
		s.Ports = append(s.Ports, p)
	}
	for _, name := range pods {
		s.Backends.Endpoints = append(s.Backends.Endpoints, cluster.BackendEndpoint{TargetRef: &model_v3.K8sRef{Kind: "Pod", Namespace: namespace, Name: name}})
	}
	return s
}

func system(kind, namespace, name string, pods ...string) middleware.System {
	s := middleware.System{ID: kind + "/" + namespace + "/" + name, Kind: kind, Namespace: namespace, Name: name}
	for _, p := range pods {
		s.Instances = append(s.Instances, middleware.Instance{Pod: p, Role: kind})
	}
	return s
}

// shop 两套 Redis、一套 TiDB、一个认不出的库：TiDB 与队列用的 Redis 共用一个对外的地址，各用各的端口
func shop(calls ...middleware.Call) *cluster.ClusterSnapshot {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	node := cluster.Node{Summary: cluster.NodeSummary{Name: "node-1"}}
	node.Addresses.All = []cluster.NodeAddr{{Type: "InternalIP", Address: "192.0.2.10"}}
	hostRedis := pod("infra", "queue-0", "192.0.2.10")
	hostRedis.Spec.HostNetwork = true
	hostRedis.Containers = []cluster.PodContainerDetail{{Ports: []cluster.ContainerPort{{ContainerPort: 6380}}}}
	outside := svc("shop", "billing-db", "", "", nil)
	outside.Summary.Type, outside.Spec.ExternalName = "ExternalName", "db.example.com"
	outside.Backends = nil
	return &cluster.ClusterSnapshot{
		Nodes: []cluster.Node{node},
		Pods:  []cluster.Pod{pod("shop", "cache-0", "10.0.0.1"), pod("shop", "cache-1", "10.0.0.2"), pod("db", "main-tidb-0", "10.0.0.3"), hostRedis, pod("shop", "docs-0", "10.0.0.5")},
		Services: []cluster.Service{
			svc("shop", "cache", "10.1.0.1", "", []string{"6379"}, "cache-0", "cache-1"),
			svc("db", "main-tidb", "10.1.0.2", "198.51.100.7", []string{"4000:30400"}, "main-tidb-0"),
			svc("infra", "queue", "10.1.0.3", "198.51.100.7", []string{"6379"}, "queue-0"),
			svc("shop", "docs", "10.1.0.5", "", []string{"27017"}, "docs-0"),
			outside,
		},
		Middleware: &middleware.Report{
			Systems: []middleware.System{system("redis", "shop", "cache", "cache-0", "cache-1"), system("redis", "infra", "queue", "queue-0"), system("tidb", "db", "main", "main-tidb-0")},
			Calls:   calls, CallsAt: &at,
		},
	}
}

func call(system, host, port string) middleware.Call {
	return middleware.Call{Namespace: "shop", Service: "checkout", K8sNamespace: "shop", System: system, Host: host, Port: port, Count: 10, PerSecond: 1}
}

func TestOf_WhichOneAnAddressIs(t *testing.T) {
	const cache, queue, tidb = "redis/shop/cache", "redis/infra/queue", "tidb/db/main"
	for name, c := range map[string]struct {
		call middleware.Call
		want string
		why  string
	}{
		"Service 短名":           {call("redis", "cache", "6379"), cache, ""},
		"短名大写带点":               {call("redis", "Cache.", "6379"), cache, ""},
		"地址里带着端口":              {call("redis", "cache:6379", ""), cache, ""},
		"带命名空间":                {call("mysql", "main-tidb.db", "4000"), tidb, ""},
		"全名":                   {call("mysql", "main-tidb.db.svc.cluster.local", "4000"), tidb, ""},
		"ClusterIP":            {call("mysql", "10.1.0.2", "4000"), tidb, ""},
		"对外的地址，端口说得出是哪一个":      {call("mysql", "198.51.100.7", "4000"), tidb, ""},
		"同一个对外的地址，另一个端口":       {call("redis", "198.51.100.7", "6379"), queue, ""},
		"同一个对外的地址，没有写端口，种类说得出": {call("mysql", "198.51.100.7", ""), tidb, ""},
		"对外的地址上没有这个端口":         {call("mysql", "198.51.100.7", "3306"), "traces/mysql/198.51.100.7:3306", WhyOutside},
		"NodePort":             {call("mysql", "192.0.2.10", "30400"), tidb, ""},
		"用节点的名字连 NodePort":     {call("mysql", "node-1", "30400"), tidb, ""},
		"节点上别的端口":              {call("mysql", "192.0.2.10", "3306"), "traces/mysql/192.0.2.10:3306", WhyNotRecognized},
		"用主机网络的 Pod":           {call("redis", "192.0.2.10", "6380"), queue, ""},
		"Pod 的地址":              {call("redis", "10.0.0.2", "6379"), cache, ""},
		"Pod 的全名":              {call("redis", "cache-1.cache.shop.svc.cluster.local", "6379"), cache, ""},
		"Pod 名加 Service":       {call("redis", "cache-1.cache", "6379"), cache, ""},
		"Pod 名加 Service 加命名空间": {call("redis", "cache-1.cache.shop", "6379"), cache, ""},
		"几个地址写在一起":             {call("redis", "cache-0.cache:6379,cache-1.cache:6379", ""), cache, ""},
		"集群里认不出的库":             {call("mongodb", "docs", "27017"), "traces/mongodb/docs:27017", WhyNotRecognized},
		"集群外面":                 {call("mysql", "db.example.com", "4000"), "traces/mysql/db.example.com:4000", WhyOutside},
		"指到集群外面的 Service":      {call("mysql", "billing-db", "3306"), "traces/mysql/billing-db:3306", WhyOutside},
		"别的命名空间里的短名":           {call("redis", "queue", "6379"), "traces/redis/queue:6379", WhyOutside},
		"自己那台机器":               {call("redis", "127.0.0.1", "6379"), "traces/redis/own_machine", WhyOwnMachine},
		"没有写地址":                {call("Redis", "", ""), "traces/redis/no_address", WhyNoAddress},
	} {
		t.Run(name, func(t *testing.T) {
			got := Of(shop(c.call))
			if users := got.Of(c.want); len(users) != 1 || users[0].Name != "checkout" {
				t.Fatalf("没有对到 %s：%+v", c.want, got.users)
			}
			why := ""
			if len(got.Places()) == 1 {
				why = got.Places()[0].Why
			}
			if why != c.why {
				t.Errorf("为什么 %q，要 %q", why, c.why)
			}
		})
	}
}

// 一个地址对上两套、种类也分不开的，算对不上，说得出是哪两套
func TestOf_OneAddressForTwo(t *testing.T) {
	snap := shop(call("redis", "198.51.100.7", ""))
	snap.Services[0].Network.LoadBalancerIngress = []string{"198.51.100.7"}
	got := Of(snap)
	want := []Place{{ID: "traces/redis/198.51.100.7", Kind: "redis", Address: "198.51.100.7", Why: WhyAmbiguous, Candidates: []string{"redis/infra/queue", "redis/shop/cache"}}}
	if !reflect.DeepEqual(got.Places(), want) || len(got.Of("redis/shop/cache"))+len(got.Of("redis/infra/queue")) != 0 {
		t.Errorf("%+v", got.Places())
	}
}

// 同一个服务连同一套的几个地址合成一行；用得多的服务在前；进程里的库不算一处
func TestOf_AddsUp(t *testing.T) {
	a, b := call("redis", "cache-0.cache", "6379"), call("redis", "cache", "6379")
	a.Databases, a.Errors, a.AvgMs, a.P95Ms = []string{"1"}, 2, 2, 9
	b.Databases, b.Count, b.PerSecond, b.AvgMs, b.P95Ms = []string{"0"}, 30, 3, 6, 7
	busy, inside := call("redis", "10.1.0.1", "6379"), call("sqlite", "", "")
	busy.Service, busy.PerSecond = "search", 20
	got := Of(shop(a, b, busy, inside))
	users := got.Of("redis/shop/cache")
	if len(users) != 2 || users[0].Name != "search" || len(got.Places()) != 0 {
		t.Fatalf("%+v，另有 %+v", users, got.Places())
	}
	want := User{ServiceRef: apm.ServiceRef{Namespace: "shop", Name: "checkout"}, Databases: []string{"0", "1"}, Addresses: []string{"cache-0.cache:6379", "cache:6379"}, Count: 40, Errors: 2, PerSecond: 4, AvgMs: 5, P95Ms: 9}
	if !reflect.DeepEqual(users[1], want) {
		t.Errorf("%+v", users[1])
	}
}

// 依赖图上的一个数据库节点只写库名：两套里有同名的库时两套都给，问到某个服务时只给它连的那套
func TestBehind(t *testing.T) {
	a, b := call("redis", "cache", "6379"), call("redis", "queue.infra", "6379")
	a.Databases, b.Databases, b.Service = []string{"0"}, []string{"0"}, "search"
	got := Of(shop(a, b, call("mysql", "main-tidb.db", "4000")))
	for _, c := range []struct{ caller, node, want string }{
		{"", "redis:0", "redis/infra/queue redis/shop/cache"}, {"shop/search", "redis:0", "redis/infra/queue"}, {"", "mysql:", "tidb/db/main"}, {"", "redis:9", ""},
	} {
		if ids := strings.Join(got.Behind(c.caller, c.node), " "); ids != c.want {
			t.Errorf("%s 的 %s：%q，要 %q", c.caller, c.node, ids, c.want)
		}
	}
}

func TestOf_NotReported(t *testing.T) {
	for name, snap := range map[string]*cluster.ClusterSnapshot{"没有快照": nil, "旧的 Station": {}, "没有查成": {Middleware: &middleware.Report{}}} {
		if Known(snap) || len(Of(snap).Places()) != 0 {
			t.Errorf("%s：当成查到了", name)
		}
	}
}
