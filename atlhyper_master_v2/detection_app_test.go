package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// change 随时刻变的一项（失败比例、慢几倍、请求是平时的几倍）；nil = 照平时
type change func(now time.Time) float64

// steps 从 at 起一直是 to
func steps(at time.Time, usual, to float64) change {
	return func(now time.Time) float64 {
		if now.Before(at) {
			return usual
		}
		return to
	}
}

// climbs 从 at 起用 over 这么久匀速变到 to，之后停在那里
func climbs(at time.Time, over time.Duration, usual, to float64) change {
	return func(now time.Time) float64 {
		return usual + (to-usual)*min(max(now.Sub(at).Seconds()/over.Seconds(), 0), 1)
	}
}

// during 只在 [at, at+lasts) 里是 to
func during(at time.Time, lasts time.Duration, usual, to float64) change {
	return func(now time.Time) float64 {
		if now.Before(at) || !now.Before(at.Add(lasts)) {
			return usual
		}
		return to
	}
}

func (c change) at(now time.Time, usual float64) float64 {
	if c == nil {
		return usual
	}
	return c(now)
}

// sceneApp 一个工作负载与它的服务
type sceneApp struct {
	overQuota bool // 命名空间的配额用完了：一个新 Pod 都建不出来
	ns, name  string
	want      int
	stateful  bool
	// daemon DaemonSet：每台一个；inPlace 换 Pod 先停再起、一次一个（StatefulSet 与 DaemonSet 的滚动更新）
	daemon, inPlace bool
	// startup 从容器起来到就绪；recreate 先停旧的再起新的
	startup  time.Duration
	recreate bool
	// newPod 新版本的 Pod 怎么过（nil = 过 startup 就绪、一直好）
	newPod func(created time.Time) podLife
	// calls 它的请求里有几成会去调用谁
	calls map[string]float64
	uses  []*sceneUse // 它调的数据库、集群外面的地址
	host  string      // 对外域名；空 = 不对外

	// 平时的请求：每秒几个（一天的平均）、一天里起伏多大、耗时中位数与离散程度、失败的比例
	rps, swing, medianMs, spread, failing float64
	// 出了事的变化
	rate, slower, fails, logErrors, heap change
	// oneSlow 其中一个副本慢几倍；usage 每个容器用了多少内存（MiB）；waits 它调用的服务变慢时，它的请求也跟着多等
	oneSlow, usage change
	// ops 分接口的服务：各接口各有快慢与失败率；空 = 不分
	ops []sceneOp
	// memory 各容器各自的内存（占上限的比例），up 是这一次起来之后多久；nil = 按 usage、再按 heap，都没有时平着
	memory func(p *scenePod, up time.Duration, now time.Time) float64
	limits map[int]string // 各版本的内存上限；没写的 512Mi
	// stretches 上限改大之后内存也跟着能涨到新的上限
	stretches bool
	waits     bool

	// argoApp 由 Argo CD 的哪个应用管；syncedAt 最近一次同步的时刻
	argoApp  string
	syncedAt time.Time
	// worseRevs 哪几个版本比原来差；holdPods、holdUntil 换到这么多个新的就停到什么时候
	worseRevs map[int]newerWorse
	holdPods  int
	holdUntil time.Time
	// rolledOut 换完过的最新一个版本（第几个，从 1 数）
	rolledOut int

	born    time.Time
	rev     int
	revs    []time.Time // 各版本什么时候发的
	reuses  map[int]int // 退回去的版本沿用哪个版本
	pods    []*scenePod
	made    int
	index   int
	window  trafficWindow
	wander  drift
	entered trafficWindow // 入口看到的：服务一个都接不了时也有（入口自己回 503）
}

func (a *sceneApp) kind() string {
	switch {
	case a.stateful:
		return "StatefulSet"
	case a.daemon:
		return "DaemonSet"
	}
	return "Deployment"
}

func (a *sceneApp) image(rev int) string {
	return fmt.Sprintf("registry.example.com/%s:1.0.%d", a.name, a.template(rev))
}

func (a *sceneApp) owner(rev int) string {
	if a.stateful || a.daemon {
		return a.name
	}
	return fmt.Sprintf("%s-rs%d", a.name, a.template(rev))
}

// release 发一个新版本；新 Pod 怎么过由 newPod 定
func (a *sceneApp) release(now time.Time, newPod func(created time.Time) podLife) {
	a.rev++
	a.revs, a.newPod = append(a.revs, now), newPod
}

// everyPod 现在在跑的每个 Pod 从此换一种过法
func (a *sceneApp) everyPod(change func(before podLife) podLife) {
	for _, p := range a.pods {
		p.life = change(p.life)
	}
}

// replaceAll 现在的 Pod 都换成新的（修好之后重新起来）
func (a *sceneApp) replaceAll(now time.Time) {
	a.newPod = nil
	for _, p := range a.pods {
		p.leaving = now
	}
}

// reconcile 控制器做的事：补够副本、滚动更新一次多起一个、等新的就绪再停一个旧的
func (w *sceneWorld) reconcile(a *sceneApp, now time.Time) {
	a.pods = slices.DeleteFunc(a.pods, func(p *scenePod) bool { return p.gone(now) })
	var fresh, old []*scenePod
	ready := 0
	for _, p := range a.pods {
		switch {
		case !p.leaving.IsZero():
			continue
		case p.rev == a.rev:
			fresh = append(fresh, p)
		default:
			old = append(old, p)
		}
		if w.serving(p, now) {
			ready++
		}
	}
	if !a.recreate && len(fresh)+len(old) > a.want { // 旧版本里没起来的先停掉（K8s 也这么做），好腾出位置起新的
		old = slices.DeleteFunc(old, func(p *scenePod) bool {
			if w.serving(p, now) {
				return false
			}
			p.leaving = now
			return true
		})
	}
	if a.recreate && len(old) > 0 {
		for _, p := range old {
			p.leaving = now
		}
		return
	}
	if a.recreate && len(a.pods) > len(fresh) {
		return // 旧的还没停完
	}
	for len(fresh) > a.want { // 缩容：先停最新的
		fresh[len(fresh)-1].leaving = now
		fresh = fresh[:len(fresh)-1]
	}
	switch {
	case len(old) == 0:
		for len(fresh) < a.want && !a.overQuota {
			fresh = append(fresh, w.startPod(a, now))
		}
	case a.holding(now) && len(fresh) >= a.holdPods && ready <= a.want: // 停在一半
	case len(fresh)+len(old) <= a.want: // 多起一个
		w.startPod(a, now)
	case ready > a.want: // 新的就绪了，停一个旧的
		old[0].leaving = now
	}
}

func (w *sceneWorld) startPod(a *sceneApp, now time.Time) *scenePod {
	p := &scenePod{name: fmt.Sprintf("%s-%d", a.owner(a.rev), a.made), node: w.place(a.index + a.made), rev: a.rev, created: now}
	if a.newPod != nil {
		p.life = a.newPod(now)
	} else {
		p.life = startsIn(now, a.startup)
	}
	a.made++
	a.pods = append(a.pods, p)
	return p
}

// place 第 n 个 Pod 放到哪台：轮着放，跳过封锁的与失联的
func (w *sceneWorld) place(n int) string {
	for i := range w.nodes {
		if node := w.nodes[(n+i)%len(w.nodes)]; !node.cordoned && !node.fullDisk && node.lostAt.IsZero() {
			return node.name
		}
	}
	return w.nodes[0].name
}

// addApp 快照里的工作负载、ReplicaSet、Service 与 Pod
func (w *sceneWorld) addApp(snap *cluster.ClusterSnapshot, a *sceneApp, now time.Time) {
	labels, want := map[string]string{"app": a.name}, int32(a.want)
	var total, updated, ready int32
	byRev := map[int][2]int32{}
	for _, p := range a.pods {
		w.addPod(snap, a, p, cmp.Or(map[string]string{"Deployment": "ReplicaSet"}[a.kind()], a.kind()), a.owner(p.rev), now)
		if !p.leaving.IsZero() { // 状态里的副本数不算正在删的
			continue
		}
		n := byRev[p.rev]
		n[0]++
		total++
		if p.rev == a.rev {
			updated++
		}
		if w.serving(p, now) {
			n[1]++
			ready++
		}
		byRev[p.rev] = n
	}
	snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: a.ns, Name: a.name, Type: "ClusterIP"}, Selector: labels})
	template := cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: a.name, Image: a.image(a.rev), Limits: map[string]string{"memory": cmp.Or(a.limits[a.rev], "512Mi")}}}}
	uid, generation := fmt.Sprintf("00000000-0000-0000-0000-%012d", a.index+1), int64(a.rev+1)
	if a.daemon {
		addDaemonSet(snap, a, cluster.DaemonSetStatus{ObservedGeneration: generation, DesiredNumberScheduled: want, CurrentNumberScheduled: total, NumberReady: ready, NumberAvailable: ready,
			NumberUnavailable: want - ready, UpdatedNumberScheduled: updated}, uid, template)
		return
	}
	if a.stateful {
		from := a.name + "-1" // 在换的时候是旧版本，换完与新版本相同
		if updated < want && a.rev > 0 {
			from = fmt.Sprintf("%s-%d", a.name, a.rev)
		} else if a.rev > 0 {
			from = fmt.Sprintf("%s-%d", a.name, a.rev+1)
		}
		snap.StatefulSets = append(snap.StatefulSets, cluster.StatefulSet{
			Summary: cluster.StatefulSetSummary{UID: uid, Generation: generation, Name: a.name, Namespace: a.ns, Replicas: want, Ready: ready, Current: total, Updated: updated, Available: ready, CreatedAt: a.born},
			Status: cluster.StatefulSetStatus{ObservedGeneration: generation, Replicas: total, ReadyReplicas: ready, CurrentReplicas: total, UpdatedReplicas: updated, AvailableReplicas: ready,
				CurrentRevision: from, UpdateRevision: fmt.Sprintf("%s-%d", a.name, a.rev+1)},
			Template: template, Labels: map[string]string{}})
		return
	}
	strategy := "RollingUpdate"
	if a.recreate {
		strategy = "Recreate"
	}
	snap.Deployments = append(snap.Deployments, cluster.Deployment{
		Summary: cluster.DeploymentSummary{UID: uid, Generation: generation, Name: a.name, Namespace: a.ns, Strategy: strategy, Replicas: want, Updated: updated, Ready: ready, Available: ready,
			Unavailable: max(want-ready, 0), CreatedAt: a.born},
		Spec:     cluster.DeploymentSpec{Replicas: &want, Selector: &cluster.LabelSelector{MatchLabels: labels}, Strategy: &cluster.DeploymentStrategy{Type: strategy}},
		Template: template,
		Status: cluster.DeploymentStatus{ObservedGeneration: generation, Replicas: total, UpdatedReplicas: updated, ReadyReplicas: ready, AvailableReplicas: ready,
			UnavailableReplicas: max(want-ready, 0)},
		Labels: map[string]string{}})
	w.annotate(&snap.Deployments[len(snap.Deployments)-1], a, now)
	for rev := range a.rev + 1 {
		if a.replaced(rev) {
			continue
		}
		n := byRev[rev]
		snap.ReplicaSets = append(snap.ReplicaSets, cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: a.ns, Name: a.owner(rev), OwnerKind: "Deployment", OwnerName: a.name, CreatedAt: a.revs[a.template(rev)]},
			Replicas: n[0], ReadyReplicas: n[1], AvailableReplicas: n[1], Revision: strconv.Itoa(rev + 1), Image: a.image(rev)})
	}
}
