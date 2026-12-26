package platformcheck

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// world 一个假的集群：每台节点几个 Pod，哪些地址连不上由 blocked 定
type world struct {
	t       *testing.T
	svc     *checkService
	now     time.Time
	nodes   []string
	pods    []cluster.Pod
	stale   []cluster.StaleKind
	mu      sync.Mutex
	asked   []string
	blocked func(address string) string // 连不上时给原因，连得上为空串
	etcd    map[string]repository.Attempt
	dns     map[string]repository.Attempt
	hang    chan struct{} // 非 nil：每次试都卡到它关掉或 ctx 取消
}

const agentNode = "node-1"

func newWorld(t *testing.T, nodes ...string) *world {
	w := &world{t: t, now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nodes: nodes, blocked: func(string) string { return "" }}
	w.svc = newService(w, Options{PodNamespace: "atlhyper", PodName: "agent", Resolver: Resolver{ClusterDomain: "cluster.local", Servers: []string{"10.96.0.10"}}}, func() time.Time { return w.now })
	w.pods = append(w.pods, cluster.Pod{Summary: cluster.PodSummary{Name: "agent", Namespace: "atlhyper", NodeName: agentNode}})
	return w
}

// add 加一个 Pod：地址按「第几台节点.第几个」编，好认是哪台上的
func (w *world) add(namespace, workload, node string, probe *cluster.Probe) *cluster.Pod {
	index := 0
	for i, n := range w.nodes {
		if n == node {
			index = i + 1
		}
	}
	p := cluster.Pod{
		Summary:    cluster.PodSummary{Namespace: namespace, Name: fmt.Sprintf("%s-%d", workload, len(w.pods)), NodeName: node, OwnerKind: "ReplicaSet", OwnerName: workload + "-rs"},
		Status:     cluster.PodStatus{Phase: "Running", PodIP: fmt.Sprintf("10.244.%d.%d", index, len(w.pods)), Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True"}}},
		Containers: []cluster.PodContainerDetail{{Name: "app", ReadinessProbe: probe}},
	}
	w.pods = append(w.pods, p)
	return &w.pods[len(w.pods)-1]
}

func httpProbe() *cluster.Probe { return &cluster.Probe{Type: "httpGet", Port: 8080, Scheme: "HTTP"} }

// full 每台节点三个命名空间各一个副本
func full(t *testing.T, nodes ...string) *world {
	w := newWorld(t, nodes...)
	for _, app := range [][2]string{{"shop", "checkout"}, {"store", "gateway"}, {"web", "page"}} {
		for _, n := range nodes {
			w.add(app[0], app[1], n, httpProbe())
		}
	}
	return w
}

func (w *world) snapshot() *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{Pods: append([]cluster.Pod(nil), w.pods...), StaleKinds: w.stale}
	api := cluster.Service{Summary: cluster.ServiceSummary{Namespace: "default", Name: "kubernetes"}, Backends: &cluster.ServiceBackends{Ports: []cluster.EndpointPort{{Name: "https", Port: 6443, Protocol: "TCP"}}}}
	dns := cluster.Service{Summary: cluster.ServiceSummary{Namespace: "kube-system", Name: "kube-dns", ClusterIP: "10.96.0.10"},
		Ports:    []cluster.ServicePort{{Name: "metrics", Port: 9153, Protocol: "TCP"}, {Name: "dns", Port: 53, Protocol: "UDP"}},
		Backends: &cluster.ServiceBackends{Ports: []cluster.EndpointPort{{Name: "metrics", Port: 9153, Protocol: "TCP"}, {Name: "dns", Port: 5353, Protocol: "UDP"}}}}
	for i, n := range w.nodes {
		ip := fmt.Sprintf("192.168.1.%d", i+1)
		snap.Nodes = append(snap.Nodes, cluster.Node{Summary: cluster.NodeSummary{Name: n, Ready: "True"}, Addresses: cluster.NodeAddresses{InternalIP: ip}})
		api.Backends.Endpoints = append(api.Backends.Endpoints, cluster.BackendEndpoint{Address: ip, Ready: true})
		if i < 2 {
			dns.Backends.Endpoints = append(dns.Backends.Endpoints, cluster.BackendEndpoint{Address: fmt.Sprintf("10.244.%d.200", i+1), Ready: true, NodeName: n,
				TargetRef: &model_v3.K8sRef{Kind: "Pod", Namespace: "kube-system", Name: "coredns-" + n}})
		}
	}
	snap.Services = []cluster.Service{api, dns}
	return snap
}

func (w *world) attempt(ctx context.Context, address string) repository.Attempt {
	w.mu.Lock()
	w.asked = append(w.asked, address)
	hang := w.hang
	w.mu.Unlock()
	if hang != nil {
		select {
		case <-ctx.Done():
			return repository.Attempt{ErrorType: cluster.EndpointErrorTimeout}
		case <-hang:
		}
	}
	if why := w.blocked(address); why != "" {
		return repository.Attempt{ErrorType: why, LatencyMs: 2000}
	}
	return repository.Attempt{OK: true, LatencyMs: 0.5}
}

func (w *world) ConnectPod(ctx context.Context, address string) repository.Attempt {
	return w.attempt(ctx, address)
}
func (w *world) ConnectKubelet(ctx context.Context, ip string) repository.Attempt {
	return w.attempt(ctx, ip)
}
func (w *world) CheckEtcd(ctx context.Context, address string) repository.Attempt {
	if a, ok := w.etcd[address]; ok {
		return a
	}
	return w.attempt(ctx, address)
}
func (w *world) ResolveName(ctx context.Context, server, name string) repository.Attempt {
	if name != "kubernetes.default.svc.cluster.local." {
		w.t.Errorf("问的名字是 %q", name)
	}
	if a, ok := w.dns[server]; ok {
		return a
	}
	return w.attempt(ctx, server)
}

// round 走 n 轮，每轮之间 30 秒，返回最后一轮的结果
func (w *world) round(n int) *cluster.PlatformChecks {
	w.t.Helper()
	for range n {
		w.now = w.now.Add(cluster.PlatformCheckInterval)
		w.svc.UpdateTargets(w.snapshot())
		w.mu.Lock()
		w.asked = nil
		w.mu.Unlock()
		w.svc.CheckOnce(context.Background())
	}
	return w.svc.Latest()
}

// podsOf 某几台节点上的 Pod 全连不上（节点自己、DNS 与 API server 不受影响）
func podsOf(numbers ...int) func(string) string {
	return func(address string) string {
		for _, n := range numbers {
			if strings.HasPrefix(address, fmt.Sprintf("10.244.%d.", n)) {
				return cluster.EndpointErrorTimeout
			}
		}
		return ""
	}
}

func nodeOf(t *testing.T, c *cluster.PlatformChecks, node string) cluster.NodeReach {
	t.Helper()
	for _, n := range c.Nodes {
		if n.Node == node {
			return n
		}
	}
	t.Fatalf("没有 %s 的结果：%+v", node, c.Nodes)
	return cluster.NodeReach{}
}
