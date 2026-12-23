package core

import (
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/nodedown"
	"AtlHyper/model_v3/cluster"
)

// all_down.go 确定全断的：工作负载一个能接请求的副本都没有、节点失联。这两种再等也看不出别的来，满一段时间就升级，
// 不等风险连着高五分钟；部分不可用、错误率、变慢的照旧等

const (
	// workloadAllDownFor 一个能接请求的副本都没有，连着这么久才算确定：停下再起一次（换节点、重启）多半在这之内
	workloadAllDownFor = 3 * time.Minute
	// nodeLostFor 节点不就绪这么久算确定失联。K8s 自己要等 40 秒收不到心跳才标不就绪，所以比工作负载短一些
	nodeLostFor = 150 * time.Second
	// allDownGap 隔这么久没看到它（这一类没采到、Agent 断着），中间断没断过不知道，重新计
	allDownGap = 90 * time.Second
	// knownWorkloadAge 主控第一次看到它时已经建出来这么久的，当成以前能接请求
	knownWorkloadAge = 10 * time.Minute
)

// workloadOutages 各集群的工作负载从什么时候起一个能接请求的副本都没有
type workloadOutages struct {
	mu       sync.Mutex
	clusters map[string]map[string]*workloadOutage // 集群 → 主体键
}

type workloadOutage struct {
	served      bool // 有过能接请求的副本：刚建出来、还没起来过的不算断
	since, seen time.Time
}

// observe 收下一份快照，返回这一刻确定全断的工作负载（主体键）
func (o *workloadOutages) observe(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) map[string]bool {
	if snap == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	before, next := o.clusters[clusterID], map[string]*workloadOutage{}
	down := map[string]bool{}
	see := func(kind, namespace, name string, created time.Time, desired, available int) {
		key := aiops.EntityKey(namespace, kind, name)
		w := before[key]
		if w == nil {
			w = &workloadOutage{served: !created.IsZero() && now.Sub(created) >= knownWorkloadAge}
		}
		next[key] = w
		switch {
		case desired <= 0: // 停着的：再开起来等于重新建
			w.served, w.since = false, time.Time{}
		case available > 0:
			w.served, w.since = true, time.Time{}
		case w.since.IsZero() || now.Sub(w.seen) > allDownGap:
			w.since = now
		}
		w.seen = now
		if w.served && !w.since.IsZero() && now.Sub(w.since) >= workloadAllDownFor {
			down[key] = true
		}
	}
	keep := func(kind string) { // 这一类没采到：记着的留下，这一轮不判
		for key, w := range before {
			if _, k, _ := aiops.SplitEntityKey(key); k == kind {
				next[key] = w
			}
		}
	}
	if snap.WorkloadsCollected("Deployment") {
		for i := range snap.Deployments {
			s := &snap.Deployments[i].Summary
			see("deployment", s.Namespace, s.Name, s.CreatedAt, int(s.Replicas), int(s.Available))
		}
	} else {
		keep("deployment")
	}
	if snap.WorkloadsCollected("StatefulSet") {
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i].Summary
			see("statefulset", s.Namespace, s.Name, s.CreatedAt, int(s.Replicas), int(s.Available))
		}
	} else {
		keep("statefulset")
	}
	if snap.WorkloadsCollected("DaemonSet") {
		for i := range snap.DaemonSets {
			s := &snap.DaemonSets[i].Summary
			see("daemonset", s.Namespace, s.Name, s.CreatedAt, int(s.DesiredNumberScheduled), int(s.NumberAvailable))
		}
	} else {
		keep("daemonset")
	}
	if o.clusters == nil {
		o.clusters = map[string]map[string]*workloadOutage{}
	}
	o.clusters[clusterID] = next
	return down
}

// markAllDown 给确定全断的主体标上：升级不再等，严重度至少「高」。两种不标：计划内的中断；从外面打不开的入口已经归在它下面、
// 告诉过人的（不用赶着再说一遍）
func (e *engine) markAllDown(clusterID string, snap *cluster.ClusterSnapshot, subjectRisks map[string]*aiops.SubjectRisk, downs []nodedown.Episode, now time.Time) {
	for key := range e.outages.observe(clusterID, snap, now) {
		if sr := subjectRisks[key]; sr != nil && !e.plannedOrTold(clusterID, key) {
			sr.AllDown = true
		}
	}
	for _, ep := range downs {
		key := aiops.EntityKey("", "node", ep.Node)
		if sr := subjectRisks[key]; sr != nil && ep.BackAt.IsZero() && now.Sub(ep.Since) >= nodeLostFor && !e.plannedOrTold(clusterID, key) {
			sr.AllDown = true
		}
	}
}

// plannedOrTold 这个主体开着的那一起是计划内的中断，或者下面归着一起从外面打不开的入口（自带检测开的，当场就告诉人；计划内的不算）
func (e *engine) plannedOrTold(clusterID, subjectKey string) bool {
	if e.sm == nil {
		return false
	}
	entry := e.sm.GetEntry(clusterID, subjectKey)
	if entry == nil || entry.IncidentID == "" {
		return false
	}
	return e.expected.has(entry.IncidentID) || slices.ContainsFunc(e.external.list(clusterID), func(x externalIncident) bool {
		return x.detector != nil && !e.expected.has(x.incidentID) && e.links.rootOf(x.incidentID) == entry.IncidentID
	})
}
