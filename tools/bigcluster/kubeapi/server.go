package kubeapi

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/tools/bigcluster/world"
)

const (
	// gzipAbove API server 对超过这么大的列表响应用 gzip（请求方声明能收时），级别 1
	gzipAbove    = 128 * 1024
	protobufType = "application/vnd.kubernetes.protobuf"
)

// Server 假接口
type Server struct {
	world *world.World
	lists map[string]*collection // 地址 → 列表
	docs  map[string]any         // 地址 → 整份 JSON（版本、有哪几组接口、入口类）

	mu      sync.Mutex
	calls   map[string]*Calls
	last    time.Time // 最近一次列表响应写完的时刻
	first   time.Time // 这一轮第一个列表请求到的时刻（TakeRound 之后重新记）
	noLists map[string]int
}

// Calls 一个地址被要了几次、一共给了多少
type Calls struct {
	Path       string
	Count      int
	PlainBytes int64 // 压缩前
	WireBytes  int64 // 实际发出去的
	ServerTime time.Duration
}

// NewServer 把集群的全部对象编码好
func NewServer(w *world.World) *Server {
	s := &Server{world: w, calls: map[string]*Calls{}, noLists: map[string]int{}}
	pods := make([]object, w.PodCount())
	for i := range pods {
		pods[i] = w.Pod(i)
	}
	podList := &collection{apiVersion: "v1", listKind: "PodList"}
	podList.replace(pods)
	namespaces, quotas, ranges, policies := w.NamespaceObjects()
	configs, secrets, accounts := w.ConfigObjects()
	services, slices, ingresses := w.Traffic()
	volumes, claims := w.Volumes()
	cronJobs, jobs := w.CronJobs()
	s.lists = map[string]*collection{
		"/api/v1/pods":                                  podList,
		"/api/v1/nodes":                                 newCollection("v1", "NodeList", w.Nodes()),
		"/api/v1/namespaces":                            newCollection("v1", "NamespaceList", namespaces),
		"/api/v1/resourcequotas":                        newCollection("v1", "ResourceQuotaList", quotas),
		"/api/v1/limitranges":                           newCollection("v1", "LimitRangeList", ranges),
		"/api/v1/configmaps":                            newCollection("v1", "ConfigMapList", configs),
		"/api/v1/secrets":                               newCollection("v1", "SecretList", secrets),
		"/api/v1/serviceaccounts":                       newCollection("v1", "ServiceAccountList", accounts),
		"/api/v1/services":                              newCollection("v1", "ServiceList", services),
		"/api/v1/events":                                newCollection("v1", "EventList", w.Events()),
		"/api/v1/persistentvolumes":                     newCollection("v1", "PersistentVolumeList", volumes),
		"/api/v1/persistentvolumeclaims":                newCollection("v1", "PersistentVolumeClaimList", claims),
		"/apis/apps/v1/deployments":                     newCollection("apps/v1", "DeploymentList", w.Deployments()),
		"/apis/apps/v1/replicasets":                     newCollection("apps/v1", "ReplicaSetList", w.ReplicaSets()),
		"/apis/apps/v1/statefulsets":                    newCollection("apps/v1", "StatefulSetList", w.StatefulSets()),
		"/apis/apps/v1/daemonsets":                      newCollection("apps/v1", "DaemonSetList", w.DaemonSets()),
		"/apis/batch/v1/cronjobs":                       newCollection("batch/v1", "CronJobList", cronJobs),
		"/apis/batch/v1/jobs":                           newCollection("batch/v1", "JobList", jobs),
		"/apis/autoscaling/v2/horizontalpodautoscalers": newCollection("autoscaling/v2", "HorizontalPodAutoscalerList", w.HPAs()),
		"/apis/networking.k8s.io/v1/ingresses":          newCollection("networking.k8s.io/v1", "IngressList", ingresses),
		"/apis/networking.k8s.io/v1/networkpolicies":    newCollection("networking.k8s.io/v1", "NetworkPolicyList", policies),
		"/apis/discovery.k8s.io/v1/endpointslices":      newCollection("discovery.k8s.io/v1", "EndpointSliceList", slices),
		"/apis/metrics.k8s.io/v1beta1/pods":             newCollection("metrics.k8s.io/v1beta1", "PodMetricsList", w.PodMetrics()),
		"/apis/metrics.k8s.io/v1beta1/nodes":            newCollection("metrics.k8s.io/v1beta1", "NodeMetricsList", w.NodeMetrics()),
	}
	s.docs = w.Documents()
	if w.Flavor.Name != "" {
		station, collector := w.OwnObjects()
		s.lists["/apis/apps/v1/statefulsets"] = newCollection("apps/v1", "StatefulSetList", append(w.StatefulSets(), station))
		s.lists["/api/v1/services"] = newCollection("v1", "ServiceList", append(services, collector))
		if deployment, pod := w.IngressWorkload(); deployment != nil {
			s.lists["/apis/apps/v1/deployments"] = newCollection("apps/v1", "DeploymentList", append(w.Deployments(), deployment))
			podList.replace(append(pods, pod))
		}
		if !w.Flavor.MetricsServer {
			delete(s.lists, "/apis/metrics.k8s.io/v1beta1/pods")
			delete(s.lists, "/apis/metrics.k8s.io/v1beta1/nodes")
		}
	}
	return s
}

// Step 让集群往前走一步，只重编变了的对象
func (s *Server) Step(now time.Time, elapsed time.Duration) {
	changed := s.world.Step(now, elapsed)
	for _, i := range changed.Pods {
		s.lists["/api/v1/pods"].set(i, s.world.Pod(i))
	}
	if changed.Events {
		s.lists["/api/v1/events"].replace(asObjects(s.world.Events()))
	}
}

// ServeHTTP 列表接口；不认识的地址照真的回 404
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if doc, ok := s.docs[r.URL.Path]; ok && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
		return
	}
	list := s.lists[r.URL.Path]
	if list == nil || r.Method != http.MethodGet {
		s.mu.Lock()
		s.noLists[r.Method+" "+r.URL.Path]++
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","message":"the server could not find the requested resource","code":404}`)
		return
	}
	started := time.Now()
	s.mu.Lock()
	if s.first.IsZero() {
		s.first = started
	}
	s.mu.Unlock()
	parts, contentType := [][]byte(nil), "application/json"
	if strings.Contains(r.Header.Get("Accept"), protobufType) {
		parts, contentType = list.protoParts(), protobufType
	} else {
		parts = list.jsonParts()
	}
	var plain int64
	for _, p := range parts {
		plain += int64(len(p))
	}
	w.Header().Set("Content-Type", contentType)
	wire := &countingWriter{to: w}
	var out io.Writer = wire
	if plain > gzipAbove && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		zw, _ := gzip.NewWriterLevel(wire, gzip.BestSpeed)
		defer s.record(r.URL.Path, plain, wire, started)
		defer zw.Close()
		out = zw
	} else {
		defer s.record(r.URL.Path, plain, wire, started)
	}
	for _, p := range parts {
		if _, err := out.Write(p); err != nil {
			return
		}
	}
}

func (s *Server) record(path string, plain int64, wire *countingWriter, started time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.calls[path]
	if c == nil {
		c = &Calls{Path: path}
		s.calls[path] = c
	}
	s.last = time.Now()
	c.Count++
	c.PlainBytes += plain
	c.WireBytes += wire.n
	c.ServerTime += s.last.Sub(started)
}

// TakeRound 这一轮第一个列表请求到的时刻、最后一个响应写完的时刻；之后从头记
func (s *Server) TakeRound() (first, last time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	first, last = s.first, s.last
	s.first = time.Time{}
	return first, last
}

// TakeCalls 到现在为止各地址被要了几次（大的在前）与要了哪些没有的地址；之后从头记
func (s *Server) TakeCalls() ([]Calls, map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Calls, 0, len(s.calls))
	for _, c := range s.calls {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PlainBytes > out[j].PlainBytes })
	missing := s.noLists
	s.calls, s.noLists = map[string]*Calls{}, map[string]int{}
	return out, missing
}

// Kind 一类对象有几个、编码后多大
type Kind struct {
	Path                  string
	Items                 int
	JSONBytes, ProtoBytes int
}

// Kinds 各类对象的个数与大小（大的在前）
func (s *Server) Kinds() []Kind {
	var out []Kind
	for path, list := range s.lists {
		items, js, pb := list.size()
		out = append(out, Kind{Path: path, Items: items, JSONBytes: js, ProtoBytes: pb})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JSONBytes > out[j].JSONBytes })
	return out
}

type countingWriter struct {
	to io.Writer
	n  int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.to.Write(p)
	c.n += int64(n)
	return n, err
}
