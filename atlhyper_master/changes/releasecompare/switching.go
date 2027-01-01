package releasecompare

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// switching.go 换版那几分钟：旧的停下来时断掉几个请求、新的刚起来缓存还空着，慢一下、错几个是换版本身带的，换完就没有了。
// 整个发布后看着变差时，另看换完之后那一段：还差才算变差（judgeCompare）。
//
// 什么时候换完的看 K8s 写在对象上的（变更记录里没有）；看不出的（旧版 Agent 不报、更新方式是 OnDelete、暂停着的、
// 已经又发了一版而之前没看到）当作发布后 swapUnknown。没有上限：换到最后还没换完的，没有「之后」可看，写看不出

const (
	// warmUp 换完之后再等这么久才算换版结束：最后一个新 Pod 就绪之后才接到请求，慢的都在它刚起来的那一两分钟
	warmUp = 3 * time.Minute
	// swapUnknown 看不出什么时候换完的，发布后这么久算换版：一两个副本一两分钟换完，再加 warmUp
	swapUnknown = 5 * time.Minute
)

// swap 一次发布换到哪了
type swap struct {
	doneAt   time.Time // 换完的时刻；看不出、还在换为零值
	swapping bool      // 还在换
	held     bool      // 人停住了、只换了一部分（先放一成）：眼下这样照样判，全部换完之后再看
}

// maxSwap 换得慢的、停在一半的，等它换完最多等这么久；到了还没换完，照已经看到的说
const maxSwap = 6 * time.Hour

// look 看一次：看哪一段，至少要有 least 这么久才判；final = 看完就定下来
type look struct {
	span
	least time.Duration
	final bool
}

// looksOf 这次发布分几次看，早的在前：发布后满 VerdictMinDuration 先看一次、满 Side 定下来。换得慢，换完之后到那时剩不下 VerdictMinDuration 的，
// 前面新旧掺着、说不出新版怎么样：那时没看出变差的先不定，从换完之后再看这么两次。waiting = 还没换完，看完了也不定。
// 又发了一版（next 不为零值）的只看到那一刻，剩下不够久的不看
func (s swap) looksOf(released, next, now time.Time) (all []look, waiting bool) {
	all = []look{{span: span{released, released.Add(VerdictMinDuration)}}, {span: span{released, released.Add(Side)}}}
	waiting = (s.swapping || s.held) && next.IsZero() && now.Before(released.Add(maxSwap))
	if at, ok := s.settledAt(released); ok && !s.held && at.Add(VerdictMinDuration).After(released.Add(Side)) && at.Before(released.Add(maxSwap)) {
		all = append(all, look{span: span{at, at.Add(VerdictMinDuration)}}, look{span: span{at, at.Add(Side)}})
	}
	if !next.IsZero() {
		for i := range all {
			all[i].to = earlier(all[i].to, next)
		}
	}
	all = slices.DeleteFunc(all, func(l look) bool { return l.to.Sub(l.from) < VerdictMinDuration })
	for i := range all {
		all[i].least, all[i].final = VerdictMinDuration, i == len(all)-1 && !waiting
	}
	return all, waiting
}

// settledAt 从什么时候起算换完之后（对齐到整分钟：同一分钟换完的几个合用一次查询）；还在换时 ok 为假
func (s swap) settledAt(released time.Time) (at time.Time, ok bool) {
	switch {
	case s.swapping:
		return at, false
	case s.doneAt.IsZero():
		return released.Add(swapUnknown), true
	}
	return later(s.doneAt, released).Add(warmUp + time.Minute - 1).Truncate(time.Minute), true
}

// span 换完之后到 end 为止那一段；还没换完、换完时已经到头了的是空的一段
func (s swap) span(released, end time.Time) span {
	if at, ok := s.settledAt(released); ok && at.Before(end) {
		return span{at, end}
	}
	return span{end, end}
}

// swapOf 快照里这个工作负载最近一版换到哪了；released 是那一版发布的时刻
func swapOf(snap *cluster.ClusterSnapshot, workloadKey string, released time.Time) swap {
	namespace, typ, name := aiops.SplitEntityKey(workloadKey)
	switch workloadKinds[typ] {
	case "Deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				return deploymentSwap(d, released)
			}
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == namespace && s.Summary.Name == name {
				if s.Status.UpdateRevision == "" || byHand(s.Spec.UpdateStrategy) {
					return swap{}
				}
				if u := s.Spec.UpdateStrategy; u != nil && u.Partition != nil && *u.Partition > 0 && s.Status.UpdatedReplicas >= s.Summary.Replicas-*u.Partition {
					return swap{held: true}
				}
				swapping := s.RollingTo() != "" || !cluster.GenerationObserved(s.Summary.Generation, s.Status.ObservedGeneration)
				return podSwap(snap, "StatefulSet", namespace, name, swapping)
			}
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			if d := &snap.DaemonSets[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				st := d.Status
				if st.DesiredNumberScheduled == 0 || byHand(d.Spec.UpdateStrategy) {
					return swap{}
				}
				swapping := st.UpdatedNumberScheduled < st.DesiredNumberScheduled || !cluster.GenerationObserved(d.Summary.Generation, st.ObservedGeneration)
				return podSwap(snap, "DaemonSet", namespace, name, swapping)
			}
		}
	}
	return swap{}
}

// byHand 控制器不自己换 Pod，等人删：没有「换完」这一刻
func byHand(u *cluster.UpdateStrategy) bool { return u != nil && u.Type == "OnDelete" }

// deploymentSwap K8s 换完时写下 Progressing = NewReplicaSetAvailable 与时刻，之后副本再坏也不改；比这次发布早的说的是上一版。
// 副本都是新的、却没有这次换完的时刻（不设期限的不写，记下发布时早已换完的写的更早）：看不出是什么时候
func deploymentSwap(d *cluster.Deployment, released time.Time) swap {
	if d.Summary.Paused || len(d.Status.Conditions) == 0 {
		return swap{held: d.Summary.Paused && d.Status.UpdatedReplicas < d.Summary.Replicas}
	}
	if !cluster.GenerationObserved(d.Summary.Generation, d.Status.ObservedGeneration) {
		return swap{swapping: true}
	}
	for _, c := range d.Status.Conditions {
		if c.Type == "Progressing" && c.Reason == "NewReplicaSetAvailable" && !c.LastUpdateTime.Before(released) {
			return swap{doneAt: c.LastUpdateTime.UTC()}
		}
	}
	st, want := d.Status, d.Summary.Replicas
	return swap{swapping: st.UpdatedReplicas < want || st.Replicas > want || st.AvailableReplicas < want}
}

// podSwap StatefulSet / DaemonSet 的状态里没有时刻：换完的取最后一个 Pod 就绪的时刻
func podSwap(snap *cluster.ClusterSnapshot, kind, namespace, name string, swapping bool) swap {
	if swapping {
		return swap{swapping: true}
	}
	pods, _ := serviceresolve.Of(snap).PodsOwnedBy(namespace, kind, name)
	var last time.Time
	for _, p := range pods {
		if at, ok := p.ReadySince(); ok {
			last = later(last, at.UTC())
		}
	}
	return swap{doneAt: last}
}

// switchingOf 换版那几分钟：整个发布后减去换完之后的
func switchingOf(after, settled *model.ReleaseWindow) *model.ReleaseSwitching {
	from, err1 := time.Parse(time.RFC3339, after.From)
	to, err2 := time.Parse(time.RFC3339, settled.From)
	if err1 != nil || err2 != nil {
		return nil
	}
	return &model.ReleaseSwitching{Minutes: int(to.Sub(from) / time.Minute), Requests: max(0, after.Requests-settled.Requests), Failed: max(0, after.Failed-settled.Failed)}
}
