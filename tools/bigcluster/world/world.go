// Package world 造一个指定大小的集群：对象按序号算出来（同一个序号每次都一样），不留类型化的副本，
// 要用时现造。字段照常见的线上写法给全（标签、注解、环境变量、managedFields、条件），量出来的大小才像真的。
package world

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Size 集群的规模。没给的数按节点数与 Pod 数推（见 withDefaults）
type Size struct {
	Nodes       int
	PodsPerNode int
	Services    int // K8s Service 的个数；0 = 每个工作负载一个
	// OldReplicaSets 每个 Deployment 留着的旧 ReplicaSet（K8s 默认最多留 10 个）
	OldReplicaSets int
	// PodChangesPerMinute 每分钟换掉几个 Pod（删一个、建一个）
	PodChangesPerMinute int
	// EventsPerMinute 每分钟几条 K8s 事件；集群里留最近一小时的
	EventsPerMinute int
}

func (s Size) withDefaults() Size {
	pods := s.Nodes * s.PodsPerNode
	if s.OldReplicaSets == 0 {
		s.OldReplicaSets = 4
	}
	if s.PodChangesPerMinute == 0 {
		s.PodChangesPerMinute = max(1, pods/500)
	}
	if s.EventsPerMinute == 0 {
		s.EventsPerMinute = max(1, pods/200)
	}
	return s
}

// workload 一个 Deployment / StatefulSet / DaemonSet
type workload struct {
	kind, namespace, name string
	replicas              int
	index                 int
	sidecar               bool
}

// podSlot 一个 Pod 的位置：属于谁、第几个副本、在哪个节点；换掉之后 generation 加一，名字与 UID 跟着变
type podSlot struct {
	owner      *workload
	ordinal    int
	node       int
	generation int
	createdAt  time.Time
}

// World 集群的全部对象。改动（Step）与读取可以并发
type World struct {
	Size   Size
	Flavor Flavor
	born   time.Time

	mu         sync.RWMutex
	namespaces []string
	workloads  []workload
	pods       []podSlot
	events     []eventSlot
	nextEvent  int
	cursor     int // 下一个要换掉的 Pod
	fields     map[string][]byte
}

var appWords = []string{"checkout", "cart", "catalog", "payment", "search", "profile", "inventory", "shipping", "pricing", "notification", "recommendation", "review"}

var nodeAgents = []string{"kube-proxy", "network-agent", "node-exporter", "log-collector", "csi-node"}

// replicaPattern Deployment 的副本数轮着取，平均 3 个
var replicaPattern = []int{2, 3, 5, 1, 4, 3}

// New 造一个集群；now 是「现在」，对象的创建时间都在它之前
func New(size Size, now time.Time) *World { return NewFlavored(size, Flavor{}, now) }

// NewFlavored 造一个集群，是给的这一种环境
func NewFlavored(size Size, flavor Flavor, now time.Time) *World {
	w := &World{Size: size.withDefaults(), Flavor: flavor, born: now.Add(-60 * 24 * time.Hour).Truncate(time.Second), fields: map[string][]byte{}}
	total := w.Size.Nodes * w.Size.PodsPerNode
	agents := min(len(nodeAgents), max(1, w.Size.PodsPerNode/4))
	appPods := total - agents*w.Size.Nodes
	teams := max(3, appPods/60)
	w.namespaces = []string{"kube-system", "default"}
	for i := range teams {
		w.namespaces = append(w.namespaces, fmt.Sprintf("team-%03d", i))
	}
	for i := range agents {
		w.workloads = append(w.workloads, workload{kind: "DaemonSet", namespace: "kube-system", name: nodeAgents[i], replicas: w.Size.Nodes, index: i})
	}
	for left := appPods; left > 0; {
		i := len(w.workloads)
		next := workload{kind: "Deployment", namespace: w.namespaces[2+i%teams], name: fmt.Sprintf("%s-%04d", appWords[i%len(appWords)], i), index: i, sidecar: i%3 == 0}
		next.replicas = min(left, replicaPattern[i%len(replicaPattern)])
		if i%20 == 0 {
			next.kind, next.replicas = "StatefulSet", min(left, 3)
		}
		left -= next.replicas
		w.workloads = append(w.workloads, next)
	}
	if w.Size.Services == 0 {
		w.Size.Services = len(w.workloads)
	}
	for i := range w.workloads {
		owner := &w.workloads[i]
		for n := range owner.replicas {
			slot := podSlot{owner: owner, ordinal: n, node: n, createdAt: w.born.Add(time.Duration(len(w.pods)) * time.Second)}
			if owner.kind != "DaemonSet" {
				slot.node = (len(w.pods)*7 + n) % w.Size.Nodes
			}
			w.pods = append(w.pods, slot)
		}
	}
	for i := range w.Size.EventsPerMinute * 60 {
		w.addEvent(now.Add(-time.Hour + time.Duration(i)*time.Hour/time.Duration(w.Size.EventsPerMinute*60)))
	}
	return w
}

// Changed 一次改动里换了哪些 Pod；事件整张表都可能变
type Changed struct {
	Pods   []int
	Events bool
}

// Step 按每分钟的改动量往前走 elapsed：换掉几个 Pod，添上事件，丢掉一小时之前的
func (w *World) Step(now time.Time, elapsed time.Duration) Changed {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out Changed
	for range int(float64(w.Size.PodChangesPerMinute)*elapsed.Minutes() + 0.5) {
		for w.pods[w.cursor].owner.kind != "Deployment" {
			w.cursor = (w.cursor + 1) % len(w.pods)
		}
		slot := &w.pods[w.cursor]
		slot.generation++
		slot.createdAt = now.Truncate(time.Second)
		out.Pods = append(out.Pods, w.cursor)
		w.cursor = (w.cursor + 1) % len(w.pods)
	}
	for range int(float64(w.Size.EventsPerMinute)*elapsed.Minutes() + 0.5) {
		w.addEvent(now)
		out.Events = true
	}
	return out
}

// Namespaces 全部命名空间的名字
func (w *World) Namespaces() []string { return w.namespaces }

// ServiceNames 前 n 个 Service（命名空间、名字、工作负载的种类），遥测按它们造
func (w *World) ServiceNames(n int) (out []ServiceName) {
	for i := range w.workloads {
		if wl := &w.workloads[i]; wl.kind != "DaemonSet" && len(out) < n {
			out = append(out, ServiceName{Namespace: wl.namespace, Name: wl.name, Kind: wl.kind})
		}
	}
	return out
}

// ServiceName 一个服务与它背后的工作负载（同名）
type ServiceName struct{ Namespace, Name, Kind string }

// NodeName 第 i 个节点
func NodeName(i int) string { return fmt.Sprintf("node-%04d", i) }

func uid(space, i, generation int) string {
	h := hexOf(32, space, i, generation)
	return h[:8] + "-" + h[8:12] + "-4" + h[13:16] + "-8" + h[17:20] + "-" + h[20:]
}

// hexOf n 个十六进制字符，由几个数定（同样的数每次一样）：UID、哈希一类的值要像真的那样压不动，
// 否则量出来的压缩后大小与压缩耗时都偏小
func hexOf(n int, seeds ...int) string {
	x := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 { // splitmix64
		x += 0x9e3779b97f4a7c15
		z := (x ^ x>>30) * 0xbf58476d1ce4e5b9
		z = (z ^ z>>27) * 0x94d049bb133111eb
		return z ^ z>>31
	}
	for _, s := range seeds {
		x ^= uint64(s)
		x = next()
	}
	var out strings.Builder
	for out.Len() < n {
		fmt.Fprintf(&out, "%016x", next())
	}
	return out.String()[:n]
}
