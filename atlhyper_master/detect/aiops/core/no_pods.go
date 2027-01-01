package core

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// no_pods.go 工作负载要几个副本、却一个 Pod 都没有（命名空间配额用完、准入拒绝、控制器停了）。
// 别的检测都看 Pod：Pod 一个都没有时没有东西可看，由这里直接给工作负载开

const (
	noPodsRisk = 0.8
	// noPodsFor 有过 Pod 的，连着这么久一个都没有才算：先停旧的再起新的多半在这之内
	noPodsFor = 3 * time.Minute
	// noPodsNewFor 刚建出来的、停着又开起来的，多等一阵
	noPodsNewFor = 10 * time.Minute
	// conditionReplicaFailure 控制器建不出 Pod 时 K8s 写在 Deployment 上的条件
	conditionReplicaFailure = "ReplicaFailure"
)

// podlessWorkloads 各集群的工作负载从什么时候起一个 Pod 都没有
type podlessWorkloads struct {
	mu       sync.Mutex
	clusters map[string]map[string]*podless // 集群 → 主体键
}

type podless struct {
	had         bool // 有过 Pod
	since, seen time.Time
}

// workloadCount 一个工作负载要几个副本、能接请求的有几个
type workloadCount struct {
	key                string
	created            time.Time
	desired, available int
}

// workloadCounts 三类工作负载；没采到的那几类（实体类型）另外给出
func workloadCounts(snap *cluster.ClusterSnapshot) (counts []workloadCount, notCollected map[string]bool) {
	notCollected = map[string]bool{}
	see := func(kind, namespace, name string, created time.Time, desired, available int32) {
		counts = append(counts, workloadCount{aiops.EntityKey(namespace, kind, name), created, int(desired), int(available)})
	}
	if notCollected["deployment"] = !snap.WorkloadsCollected("Deployment"); !notCollected["deployment"] {
		for i := range snap.Deployments {
			s := &snap.Deployments[i].Summary
			see("deployment", s.Namespace, s.Name, s.CreatedAt, s.Replicas, s.Available)
		}
	}
	if notCollected["statefulset"] = !snap.WorkloadsCollected("StatefulSet"); !notCollected["statefulset"] {
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i].Summary
			see("statefulset", s.Namespace, s.Name, s.CreatedAt, s.Replicas, s.Available)
		}
	}
	if notCollected["daemonset"] = !snap.WorkloadsCollected("DaemonSet"); !notCollected["daemonset"] {
		for i := range snap.DaemonSets {
			s := &snap.DaemonSets[i].Summary
			see("daemonset", s.Namespace, s.Name, s.CreatedAt, s.DesiredNumberScheduled, s.NumberAvailable)
		}
	}
	return counts, notCollected
}

// observe 收下一份快照，返回一个 Pod 都没有、已经够久的（主体键 → 从什么时候起）
func (w *podlessWorkloads) observe(clusterID string, counts []workloadCount, notCollected map[string]bool, pods map[string]int, now time.Time) map[string]time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	before, next, out := w.clusters[clusterID], map[string]*podless{}, map[string]time.Time{}
	for _, c := range counts {
		p := before[c.key]
		if p == nil {
			p = &podless{had: !c.created.IsZero() && now.Sub(c.created) >= knownWorkloadAge}
		}
		next[c.key] = p
		switch {
		case c.desired <= 0:
			p.had, p.since = false, time.Time{}
		case pods[c.key] > 0 || c.available > 0:
			p.had, p.since = true, time.Time{}
		case p.since.IsZero() || now.Sub(p.seen) > allDownGap:
			p.since = now
		}
		p.seen = now
		wait := noPodsNewFor
		if p.had {
			wait = noPodsFor
		}
		if !p.since.IsZero() && now.Sub(p.since) >= wait {
			out[c.key] = p.since
		}
	}
	for key, p := range before { // 这一类没采到：记着的留下，这一轮不判
		if _, kind, _ := aiops.SplitEntityKey(key); notCollected[kind] {
			next[key] = p
		}
	}
	if w.clusters == nil {
		w.clusters = map[string]map[string]*podless{}
	}
	w.clusters[clusterID] = next
	return out
}

// overlayNoPods 给一个 Pod 都没有的工作负载开：等的时间已经够了，当场开、当场告诉人
func (e *engine) overlayNoPods(clusterID string, snap *cluster.ClusterSnapshot, subjects map[string]string, subjectRisks map[string]*aiops.SubjectRisk, now time.Time) {
	if slices.ContainsFunc(snap.StaleKinds, func(k cluster.StaleKind) bool { return k.Kind == cluster.StaleKindPods }) {
		return
	}
	pods := map[string]int{}
	for i := range snap.Pods {
		if p := &snap.Pods[i]; !p.IsFinished() {
			key := aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)
			pods[cmp.Or(subjects[key], key)]++
		}
	}
	counts, notCollected := workloadCounts(snap)
	for key, since := range e.podless.observe(clusterID, counts, notCollected, pods, now) {
		i := slices.IndexFunc(counts, func(c workloadCount) bool { return c.key == key })
		none := &aiops.NoPods{Desired: counts[i].desired, Since: since, Refused: podsRefused(snap, key)}
		raiseSubject(subjectRisks, key, raised{risk: noPodsRisk, confirmed: noPodsRisk, since: since,
			signal: aiops.RiskSignal{Metric: aiops.MetricNoPods, Score: noPodsRisk, Detail: none.Words(), Reason: "100", NoPods: none}})
	}
}

// podsRefused K8s 说了控制器建不出 Pod（只有 Deployment 有这个条件）
func podsRefused(snap *cluster.ClusterSnapshot, key string) bool {
	return slices.ContainsFunc(snap.Deployments, func(d cluster.Deployment) bool {
		return aiops.EntityKey(d.Summary.Namespace, "deployment", d.Summary.Name) == key &&
			slices.ContainsFunc(d.Status.Conditions, func(c cluster.DeploymentCondition) bool {
				return c.Type == conditionReplicaFailure && c.Status == "True"
			})
	})
}
