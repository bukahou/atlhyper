package querytest

import (
	"time"

	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// MiddlewareReport 各种读数都有的一份：一主一从加哨兵的 Redis，一个 TiDB 集群，PostgreSQL 与 MySQL，一个账号没有写对的 MariaDB
const MiddlewareReport = `{"checkedAt":"2026-12-01T00:00:00Z","collecting":true,"systems":[
{"id":"redis/shop/cache","kind":"redis","namespace":"shop","name":"cache","version":"8.0.1","state":"ok","lastSeenAt":"2026-11-30T23:59:30Z","instances":[
 {"pod":"cache-1","role":"redis","version":"8.0.1","state":"ok","lastSeenAt":"2026-11-30T23:59:30Z","startedAt":"2026-11-01T00:00:00Z","memoryBytes":104857600,"connections":120,
  "redis":{"primary":true,"evictionPolicy":"allkeys-lru","maxMemoryBytes":419430400,"maxConnections":10000,"commandsPerSecond":35.5,"hitPct":91.25,"evictedPerMinute":2,"rejectedConnections":3}},
 {"pod":"cache-0","role":"redis","version":"8.0.1","state":"ok","redis":{"primary":false,"replication":{"linkUp":true,"lagBytes":60,"silentSeconds":1}}},
 {"pod":"watch-0","role":"sentinel","version":"8.0.1","state":"ok"}]},
{"id":"tidb/data/main","kind":"tidb","namespace":"data","name":"main","version":"v8.5.3","state":"ok","instances":[
 {"pod":"main-tidb-a","role":"tidb","state":"ok","connections":14,"queries":{"perSecond":20,"failedPerSecond":0.1,"avgMs":4.2,"errors":[{"class":"planner","count":3}]}},
 {"pod":"main-tikv-a","role":"tikv","state":"ok","disk":{"capacityBytes":1000,"availableBytes":700,"usedBytes":100}}],
 "storage":{"capacityBytes":3000,"usedBytes":300,"storesUp":3,"storesDown":0,"storesDisconnected":0,"storesUnhealthy":0,"storesLowSpace":0,"regionsMissingPeer":0,"regionsDownPeer":0}},
{"id":"postgresql/data/orders","kind":"postgresql","namespace":"data","name":"orders","version":"17.2","state":"ok","instances":[
 {"pod":"orders-0","role":"postgresql","state":"ok","connections":20,"database":{"primary":true,"maxConnections":100,"sizeBytes":5000,"commitsPerSecond":3,"rollbacksPerSecond":0.2,"hitPct":99.5,"deadlocks":1}},
 {"pod":"orders-1","role":"postgresql","state":"ok","connections":3,"database":{"primary":false,"maxConnections":100,"replication":{"linkUp":true,"lagSeconds":2}}}]},
{"id":"mysql/data/stock","kind":"mysql","namespace":"data","name":"stock","version":"8.4.1","state":"ok","instances":[
 {"pod":"stock-0","role":"mysql","state":"ok","connections":9,"database":{"primary":true,"maxConnections":151,"queriesPerSecond":40,"slowPerMinute":0.5,"bufferBytes":1000,"bufferUsedBytes":900}}]},
{"id":"mysql/data/notes","kind":"mysql","namespace":"data","name":"notes","version":"11.4","state":"account_invalid","instances":[
 {"pod":"notes-0","role":"mysql","state":"account_invalid","mariaDB":true,"accountKey":"mysql.data.notes","accountProblem":"placeholder"}]}]
,"accounts":{"namespace":"tools","secret":"atlhyper-middleware","workload":"atlhyper-station","unmatched":["mysql.dta.stock"],"unrecognized":2}
,"callsAt":"2026-12-01T00:00:00Z","calls":[
 {"namespace":"shop","service":"checkout","system":"redis","host":"cache-1.cache","port":"6379","k8sNamespace":"shop","databases":["0"],"count":90,"errors":9,"perSecond":0.1,"avgMs":1.5,"p95Ms":4},
 {"namespace":"shop","service":"search","system":"mysql","host":"db.example.com","port":"4000","count":9,"perSecond":0.01,"avgMs":3,"p95Ms":5},
 {"namespace":"shop","service":"search","system":"other_sql","host":"198.51.100.7","count":9,"perSecond":0.01,"avgMs":3,"p95Ms":5}]}`

func Unread(last time.Time, unavailable bool) *cluster.OTelSnapshot {
	otel := &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{}}
	for _, kind := range []string{cluster.OTelSignalNodeMetrics, cluster.OTelSignalAPMServices, cluster.OTelSignalLogs, cluster.OTelSignalIngressSLO} {
		otel.StaleSignals = append(otel.StaleSignals, cluster.StaleKind{Kind: kind, LastSuccessAt: last, Unavailable: unavailable})
	}
	return otel
}

// RenamedSnap 链路里的服务名与 K8s 对象名不同：链路叫 gateway-dev（标了 Deployment gateway），
// K8s 的 Service 与 Deployment 都叫 gateway；入口 api.example.com 转给 Service shop/gateway
func RenamedSnap() *cluster.ClusterSnapshot {
	now := time.Now()
	replicas := int32(1)
	ready := []cluster.PodCondition{{Type: "Ready", Status: "True"}}
	return &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
		Deployments: []cluster.Deployment{{
			Summary:  cluster.DeploymentSummary{Namespace: "shop", Name: "gateway", Replicas: 1, Ready: 1, Updated: 1},
			Spec:     cluster.DeploymentSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "gateway:v1"}}},
		}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "gateway-7d", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-7d-a", NodeName: "n1", OwnerKind: "ReplicaSet", OwnerName: "gateway-7d"},
			Labels: map[string]string{"app": "gateway"}, Status: cluster.PodStatus{Phase: "Running", Conditions: ready}}},
		Events: []cluster.Event{
			{CommonMeta: kube.CommonMeta{Name: "e1"}, InvolvedObject: kube.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "gateway-7d-a"}, Reason: "Unhealthy", LastTimestamp: now.Add(-time.Minute)},
			{CommonMeta: kube.CommonMeta{Name: "e2"}, InvolvedObject: kube.ResourceRef{Kind: "Deployment", Namespace: "shop", Name: "gateway"}, Reason: "ScalingReplicaSet", LastTimestamp: now},
		},
		Routes: []cluster.HostRoute{{Host: "api.example.com", Backends: []string{"shop/gateway"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{
				{Name: "gateway-dev", Namespace: "shop", Workload: "gateway", RPS: 5, SpanCount: 100, SuccessRate: 1, P95Ms: 20},
				{Name: "user-dev", Namespace: "shop", RPS: 1, SpanCount: 10, SuccessRate: 1},
			},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{{Id: "shop/gateway-dev", Name: "gateway-dev", Namespace: "shop", Type: "service"}, {Id: "shop/user-dev", Name: "user-dev", Namespace: "shop", Type: "service"}},
				Edges: []apm.TopologyEdge{{Source: "shop/gateway-dev", Target: "shop/user-dev", RPS: 1}},
			},
		},
	}
}
