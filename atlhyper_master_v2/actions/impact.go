package actions

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// request 一个 Pod 申请的 CPU（毫核）与内存（字节）；unknown = 有一项的写法认不出，两个数不全
type request struct {
	cpu, mem int64
	unknown  bool
}

func (r request) add(o request) request {
	return request{r.cpu + o.cpu, r.mem + o.mem, r.unknown || o.unknown}
}

func (r request) sub(o request) request {
	return request{r.cpu - o.cpu, r.mem - o.mem, r.unknown || o.unknown}
}

// fitsIn free 里能放几个 r；r 什么都不申请时 -1（放多少都行）
func (r request) fitsIn(free request) int {
	if r.cpu <= 0 && r.mem <= 0 {
		return -1
	}
	n := math.MaxInt
	if r.cpu > 0 {
		n = min(n, int(max(free.cpu, 0)/r.cpu))
	}
	if r.mem > 0 {
		n = min(n, int(max(free.mem, 0)/r.mem))
	}
	return n
}

func requestOf(m map[string]string) request {
	return quantitiesOf(m["cpu"], m["memory"])
}

func quantitiesOf(cpu, memory string) request {
	c, okCPU := modelv3.ParseCPU(cpu)
	m, okMem := modelv3.ParseMemory(memory)
	return request{c, m, !okCPU || !okMem}
}

// ImpactFor 做这个改动之前看「会发生什么」（方案批准前与资源页的操作弹窗共用）；对象不在快照里时为 nil
func ImpactFor(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanImpact {
	return impactOf(snap, c)
}

// impactOf 批准前看「会发生什么」：会动几个 Pod、各节点空出多少、改完的 Pod 放不放得下、改完后上限是否低于申请。
// 对象不在快照里时为 nil
func impactOf(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanImpact {
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return nil
	}
	out := &model.PlanImpact{Fits: model.FitsUnknown, Room: []model.PlanNodeRoom{}, Short: []string{}, Warnings: []model.Phrase{}}
	oldReq, newReq := podRequest(w, c, nil), podRequest(w, c, out)
	out.PodCPUMilli, out.PodMemoryBytes = newReq.cpu, newReq.mem

	free, known := nodeFree(snap)
	known = known && !oldReq.unknown && !newReq.unknown
	pods := activePods(snap, w)
	for _, n := range sortedKeys(free) {
		if newReq.unknown {
			break // 改完的 Pod 要多少都不知道：不写每个节点能放几个
		}
		out.Room = append(out.Room, model.PlanNodeRoom{Node: n, CPUFreeMilli: free[n].cpu, MemoryFreeBytes: free[n].mem, Fits: newReq.fitsIn(free[n])})
	}
	sum := func(r request, extra map[string]request) int {
		total := 0
		for n, f := range free {
			k := r.fitsIn(f.add(extra[n]))
			if k < 0 {
				return math.MaxInt
			}
			total += k
		}
		return total
	}

	switch c.Kind {
	case model.ChangeScale:
		cur := int32(0)
		if w.replicas != nil {
			cur = *w.replicas
		}
		if c.Replicas != nil && *c.Replicas >= cur {
			out.Add = int(*c.Replicas - cur)
		} else if c.Replicas != nil {
			out.Remove = int(cur - *c.Replicas)
		}
		out.Need = out.Add
		if out.Add == 0 {
			out.Fits = model.FitsYes
		} else if known {
			out.Fits = verdictOf(sum(newReq, nil) >= out.Add)
		}
		return out
	}

	out.Recreate = len(pods)
	if !known {
		return out
	}
	if surge, rolling := surgeOf(w); rolling {
		// 先建后删：先要同时放下 surge 个新 Pod；全部换完后（旧的腾出来）要放得下全部
		out.Need = surge
		freed := map[string]request{}
		for _, p := range pods {
			freed[p.Summary.NodeName] = freed[p.Summary.NodeName].add(oldReq)
		}
		out.Fits = verdictOf(sum(newReq, nil) >= surge && sum(newReq, freed) >= int(w.want))
		return out
	}
	// 先删后建：每个 Pod 在原节点上，腾出自己旧的申请后放不放得下新的（DaemonSet 一定回原节点；StatefulSet 按原节点看，偏保守）
	short := map[string]bool{}
	for _, p := range pods {
		f, ok := free[p.Summary.NodeName]
		if !ok {
			continue // 节点不就绪或封锁了：这个 Pod 本来就在等别的节点
		}
		if k := newReq.fitsIn(f.add(requestOfPod(p))); k == 0 {
			short[p.Summary.NodeName] = true
		}
	}
	for n := range short {
		out.Short = append(out.Short, n)
	}
	sort.Strings(out.Short)
	out.Fits = verdictOf(len(out.Short) == 0)
	return out
}

func verdictOf(ok bool) string {
	if ok {
		return model.FitsYes
	}
	return model.FitsNo
}

// podRequest 一个 Pod 的申请：模板里各容器相加；改资源时按改完的算（out 不为 nil 时顺带记下改完后上限低于申请的提醒）
func podRequest(w *workload, c model.PlanChange, out *model.PlanImpact) request {
	var total request
	for _, ct := range w.template.Containers {
		req, lim := ct.Requests, ct.Limits
		if c.Kind == model.ChangeSetResources && ct.Name == c.Container {
			req, lim = merged(req, c.Requests), merged(lim, c.Limits)
			if out != nil {
				for _, key := range command.LimitsBelowRequests(req, lim) {
					out.Warnings = append(out.Warnings, model.NewPhrase(model.PlanLimitBelowRequest, map[string]any{"key": key, "request": req[key], "limit": lim[key]}))
				}
			}
		}
		total = total.add(requestOf(req))
	}
	return total
}

func merged(base, changed map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(changed))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range changed {
		out[k] = v
	}
	return out
}

func requestOfPod(p *cluster.Pod) request {
	var total request
	for _, ct := range p.Containers {
		total = total.add(requestOf(ct.Requests))
	}
	return total
}

// nodeFree 能放新 Pod 的节点（就绪、没封锁）：可分配减去没结束的 Pod 的申请。known = 至少一个节点有可分配量，
// 且没有一个节点的数量认不出（剩多少不知道的节点不列，这时放不放得下也不下结论）
func nodeFree(snap *cluster.ClusterSnapshot) (map[string]request, bool) {
	out, known := map[string]request{}, true
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		if !n.IsReady() || !n.IsSchedulable() {
			continue
		}
		alloc := quantitiesOf(n.Allocatable.CPU, n.Allocatable.Memory)
		if alloc.unknown {
			known = false
			continue
		}
		if alloc.cpu <= 0 || alloc.mem <= 0 {
			continue
		}
		out[n.Summary.Name] = alloc
	}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if f, ok := out[p.Summary.NodeName]; ok && p.Status.Phase != "Succeeded" && p.Status.Phase != "Failed" {
			out[p.Summary.NodeName] = f.sub(requestOfPod(p))
		}
	}
	for name, f := range out {
		if f.unknown {
			known = false
			delete(out, name)
		}
	}
	return out, known && len(out) > 0
}

// activePods 这个对象名下没结束的 Pod
func activePods(snap *cluster.ClusterSnapshot, w *workload) []*cluster.Pod {
	all, _ := serviceresolve.Of(snap).PodsOwnedBy(w.namespace, w.kind, w.name)
	out := all[:0:0]
	for _, p := range all {
		if p.Status.Phase != "Succeeded" && p.Status.Phase != "Failed" {
			out = append(out, p)
		}
	}
	return out
}

// surgeOf Deployment 滚动更新时最多同时多出几个（maxSurge；百分比向上取整，默认 25%）；先删后建（Recreate、maxSurge 为 0、
// StatefulSet、DaemonSet）时 rolling = false
func surgeOf(w *workload) (int, bool) {
	if w.kind != "Deployment" {
		return 0, false
	}
	value := "25%"
	if w.strategy != nil {
		if w.strategy.Type == "Recreate" {
			return 0, false
		}
		if w.strategy.RollingUpdate != nil && w.strategy.RollingUpdate.MaxSurge != "" {
			value = w.strategy.RollingUpdate.MaxSurge
		}
	}
	n := 0
	if pct, ok := strings.CutSuffix(value, "%"); ok {
		p, _ := strconv.Atoi(pct)
		n = int(math.Ceil(float64(w.want) * float64(p) / 100))
	} else {
		n, _ = strconv.Atoi(value)
	}
	return n, n > 0
}

func sortedKeys(m map[string]request) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
