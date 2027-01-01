package atlhyper_master_v2

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 小集群里另外几种样子：先停再起的换 Pod、DaemonSet、只有一个副本慢、上游跟着等、节点赶走 Pod、Argo CD 同步带来的发布

// reconcileInPlace StatefulSet 与 DaemonSet 的控制器：缺哪个位置补哪个；更新时一次停一个、从最后一个位置往前，等新的就绪再停下一个
func (w *sceneWorld) reconcileInPlace(a *sceneApp, now time.Time) {
	a.pods = slices.DeleteFunc(a.pods, func(p *scenePod) bool { return p.gone(now) })
	settled := len(a.pods) == a.want
	for slot := range a.want {
		i := slices.IndexFunc(a.pods, func(p *scenePod) bool { return p.slot == slot })
		if i < 0 {
			w.startPod(a, now).at(w, a, slot)
			settled = false
			continue
		}
		settled = settled && w.serving(a.pods[i], now)
	}
	if !settled {
		return
	}
	slices.SortFunc(a.pods, func(x, y *scenePod) int { return y.slot - x.slot })
	if i := slices.IndexFunc(a.pods, func(p *scenePod) bool { return p.rev != a.rev }); i >= 0 {
		a.pods[i].leaving = now
	}
}

// at 放到第 slot 个位置：StatefulSet 的名字跟着位置走，DaemonSet 的节点跟着位置走
func (p *scenePod) at(w *sceneWorld, a *sceneApp, slot int) {
	p.slot = slot
	if a.stateful {
		p.name = fmt.Sprintf("%s-%d", a.name, slot)
	}
	if a.daemon {
		p.node = w.nodes[slot].name
	}
}

// addInPlace 加一个先停再起换 Pod 的工作负载（原来就在跑）
func (w *sceneWorld) addInPlace(a *sceneApp) *sceneApp {
	a.inPlace = true
	if a.daemon {
		a.want = len(w.nodes)
	}
	w.add(a)
	for slot, p := range a.pods {
		p.at(w, a, slot)
	}
	return a
}

func addDaemonSet(snap *cluster.ClusterSnapshot, a *sceneApp, status cluster.DaemonSetStatus, running int32, uid string, template cluster.PodTemplate) {
	snap.DaemonSets = append(snap.DaemonSets, cluster.DaemonSet{
		Summary: cluster.DaemonSetSummary{UID: uid, Generation: status.ObservedGeneration, Name: a.name, Namespace: a.ns, DesiredNumberScheduled: status.DesiredNumberScheduled,
			CurrentNumberScheduled: running, NumberReady: status.NumberAvailable, NumberAvailable: status.NumberAvailable, NumberUnavailable: status.DesiredNumberScheduled - status.NumberAvailable,
			UpdatedNumberScheduled: status.UpdatedNumberScheduled, CreatedAt: a.born},
		Status: status, Template: template, Labels: map[string]string{}})
}

// lag 这个服务的一个请求此刻比平时平均多等几毫秒：自己慢的，加上它也在等的
func (w *sceneWorld) lag(a *sceneApp, at time.Time) float64 {
	extra := a.medianMs * (a.slower.at(at, 1) - 1)
	if a.waits {
		for _, name := range slices.Sorted(maps.Keys(a.calls)) {
			extra += a.calls[name] * w.lag(w.app(name), at)
		}
	}
	return extra
}

// uneven 各个请求不一样慢的时候怎么掷：有一个副本慢，或调用的服务慢了要多等；都没有时为 nil
func (w *sceneWorld) uneven(rng *rand.Rand, a *sceneApp, at time.Time, alive int) func() (times, plus float64) {
	slow, waits := a.oneSlow.at(at, 1), map[string]float64{}
	if a.waits {
		for name := range a.calls {
			if extra := w.lag(w.app(name), at); extra > 0 {
				waits[name] = extra
			}
		}
	}
	waiting := 0.0
	for _, u := range a.uses {
		waiting += u.waiting(at)
	}
	share, newer := 0.0, newerWorse{}
	if len(a.worseRevs) > 0 {
		share, newer = w.newerAt(a, at)
	}
	if slow == 1 && len(waits) == 0 && waiting == 0 && (share == 0 || newer.slower <= 1) {
		return nil
	}
	callees := slices.Sorted(maps.Keys(waits))
	return func() (times, plus float64) {
		times, plus = 1, waiting
		if slow != 1 && rng.Float64()*float64(alive) < 1 {
			times = slow
		}
		if share > 0 && newer.slower > 1 && rng.Float64() < share {
			times *= newer.slower
		}
		for _, name := range callees {
			if rng.Float64() < a.calls[name] {
				plus += waits[name] * math.Exp(0.4*rng.NormFloat64())
			}
		}
		return times, plus
	}
}

// evictedPod 因节点压力被赶走的 Pod
type evictedPod struct {
	app *sceneApp
	pod *scenePod
}

// pressOut 节点有压力：赶走上面的一个 Pod，由控制器在别处重建；没有可赶的了返回 false
func (w *sceneWorld) pressOut(node string, now time.Time) bool {
	for _, a := range w.apps {
		for i, p := range a.pods {
			if p.node != node || !p.leaving.IsZero() {
				continue
			}
			a.pods = slices.Delete(slices.Clone(a.pods), i, i+1)
			p.life = func(time.Time) podFace {
				return podFace{phase: "Failed", state: "terminated", reason: "ContainerStatusUnknown", why: "Evicted", readySince: now, event: "Evicted", message: "The node was low on resource: ephemeral-storage.", eventAt: now}
			}
			w.evicted = append(w.evicted, evictedPod{a, p})
			return true
		}
	}
	return false
}

// sync Argo CD 把一个提交同步下来：这几个工作负载一起发新版本
func (w *sceneWorld) sync(app, commit string, now time.Time, newPod func(created time.Time) podLife, names ...string) {
	done := now.Add(5 * time.Second)
	if w.syncs == nil {
		w.syncs = map[string][]cluster.ArgoSync{}
	}
	w.syncs[app] = append(w.syncs[app], cluster.ArgoSync{StartedAt: now, FinishedAt: &done, Revision: commit, Automated: true})
	for _, name := range names {
		a := w.app(name)
		a.argoApp, a.syncedAt = app, now
		if commit != firstCommit {
			a.release(now, newPod)
		}
	}
}

const (
	firstCommit  = "1111111aaaaaaa"
	secondCommit = "2222222bbbbbbb"
)

func (w *sceneWorld) addSyncs(snap *cluster.ClusterSnapshot) {
	for _, app := range slices.Sorted(maps.Keys(w.syncs)) {
		snap.ArgoApps = append(snap.ArgoApps, cluster.ArgoApp{Namespace: "argocd", Name: app, AutoSync: true, Syncs: w.syncs[app]})
	}
}

// annotate Deployment 上 Argo CD 留下的记号，与控制器写的两个条件
func (w *sceneWorld) annotate(d *cluster.Deployment, a *sceneApp, now time.Time) {
	if a.argoApp != "" {
		d.Annotations = map[string]string{"argocd.argoproj.io/tracking-id": fmt.Sprintf("%s:apps/Deployment:%s/%s", a.argoApp, a.ns, a.name)}
		d.FieldManagers = []cluster.FieldManager{{Manager: "argocd-controller", Operation: "Apply", Time: &a.syncedAt}}
	}
	if !w.conditions {
		return
	}
	d.Summary.Paused = a.holding(now)
	moved := a.revs[a.rev] // 发布最近一次有进展的时刻：新 Pod 建出来、就绪都算
	for _, p := range a.pods {
		if p.rev == a.rev {
			moved = maxTime(moved, p.created)
			if face := p.life(now); face.ready {
				moved = maxTime(moved, face.readySince)
			}
		}
	}
	condition := func(typ, status, reason string, at time.Time) {
		d.Status.Conditions = append(d.Status.Conditions, cluster.DeploymentCondition{Type: typ, Status: status, Reason: reason, LastUpdateTime: at, LastTransitionTime: at})
	}
	if d.Summary.Available >= int32(a.want-a.want/4) {
		condition("Available", "True", "MinimumReplicasAvailable", moved)
	} else {
		condition("Available", "False", "MinimumReplicasUnavailable", moved)
	}
	if d.Summary.Updated >= int32(a.want) && d.Summary.Available >= int32(a.want) {
		a.rolledOut = a.rev + 1
	}
	switch {
	case a.rolledOut == a.rev+1: // 这个版本换完过一次：之后副本再坏，K8s 也不会改说发布没有进展
		condition("Progressing", "True", "NewReplicaSetAvailable", moved)
	case a.holding(now):
		condition("Progressing", "Unknown", "DeploymentPaused", moved)
	case now.Sub(moved) > 10*time.Minute:
		condition("Progressing", "False", "ProgressDeadlineExceeded", moved.Add(10*time.Minute))
	default:
		condition("Progressing", "True", "ReplicaSetUpdated", moved)
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// pullsSecondTime 第一次拉镜像失败，过 25 秒再拉就成了
func pullsSecondTime(created time.Time) podLife {
	return func(now time.Time) podFace {
		if now.Sub(created) >= 25*time.Second {
			face := startsIn(created.Add(25*time.Second), 20*time.Second)(now)
			face.event, face.message, face.eventAt = "Failed", "Failed to pull image: i/o timeout", created.Add(8*time.Second)
			return face
		}
		face := neverPulls(created)(now)
		if face.event != "" {
			face.message = "Failed to pull image: i/o timeout"
		}
		return face
	}
}

// blinks 从 first 起坏 bad 这么久、好 good 这么久，反复到 until；容器照常在跑
func blinks(first time.Time, bad, good time.Duration, until time.Time, before podLife) podLife {
	return func(now time.Time) podFace {
		if now.Before(first) || !now.Before(until) {
			face := before(now)
			if !now.Before(until) {
				face.readySince = until
			}
			return face
		}
		began := first.Add(now.Sub(first).Truncate(bad + good))
		if now.Before(began.Add(bad)) {
			return losesReady(began, before)(now)
		}
		return running(began.Add(bad))
	}
}
