// 按名字找工作负载：模型常拿链路里的服务名（或 K8s Service 名）当 Deployment 名查，两者可以不同。
// 先按工作负载自己的名字，再按服务与工作负载的对应规则（serviceresolve，与服务页、依赖图同一份）认；认不到时给出最像的几个。
// list_changes 与 query_cluster 共用；⛔ 不另写一套对应规则，⛔ 认不到时不当成「没有变更」「没有这个问题」
package tools

import (
	"slices"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

// nameMeaning 这个名字是按什么认到工作负载的
type nameMeaning string

const (
	nameOfWorkload  nameMeaning = "workload"       // 就是工作负载自己的名字（类型可能与问的不同）
	nameOfTraced    nameMeaning = "traced_service" // 链路里的服务名
	nameOfK8sSvc    nameMeaning = "k8s_service"    // K8s Service 名
	maxSimilarNames             = 3
	// minNameSimilarity 名字的相似度（相邻两字的重合程度，0–1）到这里才算「像」
	minNameSimilarity = 0.45
)

// nameMeaningTexts 写给模型的叫法
var nameMeaningTexts = map[nameMeaning]string{nameOfTraced: "链路里的服务名", nameOfK8sSvc: "K8s Service 名"}

// workloadRef 一个工作负载
type workloadRef struct{ Kind, Namespace, Name string }

func (w workloadRef) entityKey() string {
	return aiops.EntityKey(w.Namespace, strings.ToLower(w.Kind), w.Name)
}
func (w workloadRef) text() string { return aiops.DescribeEntity(w.entityKey()) }

// workloadLookup 按名字找的结果
type workloadLookup struct {
	// Found 认到的（一般一个；同名服务的几个环境落在不同工作负载、没写命名空间而几处同名时是几个）
	Found   []workloadRef
	Meaning nameMeaning
	// Service 认得这个名字的服务，但对不上工作负载（Found 为空）；Pods 那个服务选中的 Pod（不属于同一个内置工作负载时）
	Service bool
	Pods    []string
	// Uncollected 这几类工作负载这一轮没采到（Found 为空时才算）：不能说没有
	Uncollected []string
	// Similar 名字最像的几个（Found 为空时才算）
	Similar []workloadRef
}

// lookupWorkload 在快照里按名字找工作负载。preferService：问的就是一个服务（先按服务认）。namespace 为空 = 没写命名空间，各命名空间都找。
// 名单命名空间里的一律当没有
func lookupWorkload(snap *cluster.ClusterSnapshot, namespace, name string, preferService bool, hidden testtools.List) workloadLookup {
	if snap == nil || name == "" {
		return workloadLookup{}
	}
	all := visibleWorkloads(snap, hidden)
	byName := func() (workloadLookup, bool) {
		var hits []workloadRef
		for _, w := range all {
			if w.Name == name && (namespace == "" || w.Namespace == namespace) {
				hits = append(hits, w)
			}
		}
		return workloadLookup{Found: hits, Meaning: nameOfWorkload}, len(hits) > 0
	}
	if !preferService {
		if got, ok := byName(); ok {
			return got
		}
	}
	svc := lookupByService(snap, namespace, name, hidden)
	if len(svc.Found) > 0 || len(svc.Pods) > 0 {
		return svc
	}
	if got, ok := byName(); ok {
		return got
	}
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		if !snap.WorkloadsCollected(kind) {
			svc.Uncollected = append(svc.Uncollected, kind)
		}
	}
	svc.Similar = similarWorkloads(snap, all, namespace, name, hidden)
	return svc
}

// visibleWorkloads 快照里的工作负载（Deployment / StatefulSet / DaemonSet / Job / CronJob，名单命名空间里的不算）
func visibleWorkloads(snap *cluster.ClusterSnapshot, hidden testtools.List) []workloadRef {
	var out []workloadRef
	add := func(kind, ns, name string) {
		if !hidden.HasNamespace(ns) {
			out = append(out, workloadRef{Kind: kind, Namespace: ns, Name: name})
		}
	}
	for i := range snap.Deployments {
		add("Deployment", snap.Deployments[i].Summary.Namespace, snap.Deployments[i].Summary.Name)
	}
	for i := range snap.StatefulSets {
		add("StatefulSet", snap.StatefulSets[i].Summary.Namespace, snap.StatefulSets[i].Summary.Name)
	}
	for i := range snap.DaemonSets {
		add("DaemonSet", snap.DaemonSets[i].Summary.Namespace, snap.DaemonSets[i].Summary.Name)
	}
	for i := range snap.CronJobs {
		add("CronJob", snap.CronJobs[i].Namespace, snap.CronJobs[i].Name)
	}
	for i := range snap.Jobs {
		add("Job", snap.Jobs[i].Namespace, snap.Jobs[i].Name)
	}
	return out
}

// lookupByService 把名字当服务名（链路里的，或 K8s Service 的）按对应规则认。同名服务的几个环境落在不同的工作负载时全给
func lookupByService(snap *cluster.ClusterSnapshot, namespace, name string, hidden testtools.List) workloadLookup {
	rs := serviceresolve.Of(snap)
	namespaces := []string{namespace}
	if namespace == "" {
		namespaces = serviceNamespaces(snap, name)
	}
	var out workloadLookup
	seen := map[string]bool{}
	for _, ns := range namespaces {
		if hidden.HasNamespace(ns) {
			continue
		}
		traced, k8s := rs.KnownInTraces(ns, name), hasK8sService(snap, ns, name)
		if !traced && !k8s {
			continue
		}
		out.Service = true
		if out.Meaning == "" {
			out.Meaning = nameOfK8sSvc
			if traced {
				out.Meaning = nameOfTraced
			}
		}
		// 逐个环境认：不分环境时几个环境的工作负载只会挑出一个
		var targets []serviceresolve.ServiceTarget
		for _, env := range serviceEnvironments(snap, ns, name) {
			targets = append(targets, rs.ResolveServiceEnv(ns, name, &env))
		}
		if !slices.ContainsFunc(targets, func(t serviceresolve.ServiceTarget) bool { return t.Workload != "" }) {
			targets = append(targets, rs.ResolveService(ns, name))
		}
		for _, t := range targets {
			if hidden.HasNamespace(t.K8sNamespace) {
				continue
			}
			if key := t.ObjectKey(); key != "" && !seen[key] {
				seen[key] = true
				out.Found = append(out.Found, workloadRef{Kind: t.Kind, Namespace: t.K8sNamespace, Name: t.Workload})
			}
			if t.Workload == "" {
				for _, p := range t.Pods {
					if key := p.Summary.Namespace + "/" + p.Summary.Name; !seen[key] {
						seen[key] = true
						out.Pods = append(out.Pods, key)
					}
				}
			}
		}
	}
	if len(out.Found) > 0 {
		out.Pods = nil
	}
	return out
}

func hasK8sService(snap *cluster.ClusterSnapshot, namespace, name string) bool {
	return slices.ContainsFunc(snap.Services, func(s cluster.Service) bool { return s.Summary.Namespace == namespace && s.Summary.Name == name })
}

// serviceNamespaces 哪些命名空间里有叫这个的服务（链路里的、K8s 的），排序
func serviceNamespaces(snap *cluster.ClusterSnapshot, name string) []string {
	var out []string
	for i := range snap.Services {
		if snap.Services[i].Summary.Name == name {
			out = append(out, snap.Services[i].Summary.Namespace)
		}
	}
	if snap.OTel != nil {
		for i := range snap.OTel.APMServices {
			if snap.OTel.APMServices[i].Name == name {
				out = append(out, snap.OTel.APMServices[i].Namespace)
			}
		}
		for i := range snap.OTel.ServiceWorkloads {
			if snap.OTel.ServiceWorkloads[i].Service == name {
				out = append(out, snap.OTel.ServiceWorkloads[i].Namespace)
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// serviceEnvironments 链路里这个服务最近报过的环境，排序；最近的服务列表里没有它时按记下的对应
func serviceEnvironments(snap *cluster.ClusterSnapshot, namespace, name string) []string {
	if snap.OTel == nil {
		return nil
	}
	var out []string
	for i := range snap.OTel.APMServices {
		if a := &snap.OTel.APMServices[i]; a.Namespace == namespace && a.Name == name {
			out = append(out, a.Environment)
		}
	}
	if len(out) == 0 {
		for i := range snap.OTel.ServiceWorkloads {
			if w := &snap.OTel.ServiceWorkloads[i]; w.Namespace == namespace && w.Service == name {
				out = append(out, w.Environment)
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// similarWorkloads 名字最像的几个：同名但在别的命名空间的在前，再是同命名空间里名字（或它在链路里的服务名）相近的。
// 没写命名空间时各命名空间都比
func similarWorkloads(snap *cluster.ClusterSnapshot, all []workloadRef, namespace, name string, hidden testtools.List) []workloadRef {
	scores := map[workloadRef]float64{}
	offer := func(w workloadRef, called string) {
		s := nameSimilarity(name, called)
		switch {
		case called == name && w.Namespace != namespace:
			s = 1
		case namespace != "" && w.Namespace != namespace:
			return
		}
		if s >= minNameSimilarity && s > scores[w] {
			scores[w] = s
		}
	}
	for _, w := range all {
		if w.Kind != "Job" { // Job 名带编号、一个 CronJob 一大串，会把别的挤掉
			offer(w, w.Name)
		}
	}
	if snap.OTel != nil {
		rs := serviceresolve.Of(snap)
		for i := range snap.OTel.APMServices {
			a := &snap.OTel.APMServices[i]
			if a.Name != name && nameSimilarity(name, a.Name) < minNameSimilarity {
				continue
			}
			if t := rs.ResolveServiceEnv(a.Namespace, a.Name, &a.Environment); t.Workload != "" && !hidden.HasNamespace(t.K8sNamespace) {
				offer(workloadRef{Kind: t.Kind, Namespace: t.K8sNamespace, Name: t.Workload}, a.Name)
			}
		}
	}
	out := make([]workloadRef, 0, len(scores))
	for w := range scores {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		if scores[out[i]] != scores[out[j]] {
			return scores[out[i]] > scores[out[j]]
		}
		return out[i].entityKey() < out[j].entityKey()
	})
	return out[:min(len(out), maxSimilarNames)]
}

// nameSimilarity 两个名字相邻两字的重合程度（Dice 系数，0–1），不分大小写；其中一个是另一个的一段时至少 0.6
func nameSimilarity(a, b string) float64 {
	a, b = strings.ToLower(a), strings.ToLower(b)
	if a == b {
		return 1
	}
	if len(a) < 2 || len(b) < 2 {
		return 0
	}
	pairs := map[string]int{}
	for i := 0; i+2 <= len(a); i++ {
		pairs[a[i:i+2]]++
	}
	common := 0
	for i := 0; i+2 <= len(b); i++ {
		if pairs[b[i:i+2]] > 0 {
			pairs[b[i:i+2]]--
			common++
		}
	}
	s := 2 * float64(common) / float64(len(a)+len(b)-2)
	if len(a) >= 3 && len(b) >= 3 && (strings.Contains(a, b) || strings.Contains(b, a)) {
		s = max(s, 0.6)
	}
	return s
}

func workloadTexts(list []workloadRef) string {
	parts := make([]string, len(list))
	for i, w := range list {
		parts[i] = w.text()
	}
	return strings.Join(parts, "、")
}

// similarText 「名字最像的：…」；一个像的都没有时说没有
func (l workloadLookup) similarText() string {
	if len(l.Similar) == 0 {
		return "没有名字相近的工作负载"
	}
	return "名字最像的：" + workloadTexts(l.Similar)
}

// nameHint 按类型与名字查不到对象时补的一句：这个名字认到了谁（按什么认的）、认不到时最像的几个。
// 真有这个对象、不是工作负载与 Pod 这几类、没写命名空间或名字、读不到快照时为空串
func nameHint(snap *cluster.ClusterSnapshot, kind, namespace, name string, hidden testtools.List) string {
	if snap == nil || namespace == "" || name == "" {
		return ""
	}
	// 名单命名空间里的按集群里没有它来答：与点名一个不存在的对象同样的回答
	if has, known := snap.HasObject(namespace, kind, name); !known || (has && !hidden.HasNamespace(namespace)) {
		return ""
	}
	asked := kind + " " + namespace + "/" + name
	l := lookupWorkload(snap, namespace, name, false, hidden)
	switch {
	case len(l.Found) > 0 && l.Meaning == nameOfWorkload:
		return "没有 " + asked + "：叫这个名字的是 " + workloadTexts(l.Found)
	case len(l.Found) > 0:
		return "没有 " + asked + "：「" + name + "」是" + nameMeaningTexts[l.Meaning] + "，按服务与工作负载的对应认到 " + workloadTexts(l.Found) + "，按它查"
	case len(l.Pods) > 0:
		return "没有 " + asked + "：「" + name + "」是" + nameMeaningTexts[l.Meaning] + "，它的 Pod：" + strings.Join(l.Pods[:min(len(l.Pods), maxSimilarNames)], "、")
	case len(l.Uncollected) > 0:
		return "这一轮没采到 " + strings.Join(l.Uncollected, "、") + " 的列表，认不出这个名字是谁"
	}
	return "集群里现在没有 " + asked + "（名字可能不对，或已经删掉）；" + l.similarText()
}

// snapshotOf 读快照；没接上、读不到时为 nil（提示少一句，不影响结果）
func snapshotOf(snapshots SnapshotReader, clusterID string) *cluster.ClusterSnapshot {
	if snapshots == nil {
		return nil
	}
	snap, err := snapshots.GetSnapshot(clusterID)
	if err != nil {
		return nil
	}
	return snap
}
