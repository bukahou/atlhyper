package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// podFace 一个 Pod 的容器此刻的样子
type podFace struct {
	unscheduled          bool // 还没排上节点
	phase, state, reason string
	ready                bool
	readySince           time.Time // 就绪条件最近一次变化的时刻
	restarts             int32
	lastReason           string // 上一次结束的原因与时刻
	lastAt               time.Time
	why                  string // 整个 Pod 的原因（被赶走的是 Evicted）
	event                string // 这时候 K8s 在这个 Pod 上报的 Warning 事件的 Reason；空 = 没有
	message              string
	eventAt              time.Time // 最近一次报的时刻
}

// podLife 一个 Pod 从建出来起怎么过；给时刻，得那一刻的样子
type podLife func(now time.Time) podFace

func running(since time.Time) podFace {
	return podFace{phase: "Running", state: "running", ready: true, readySince: since}
}

// startsIn 拉镜像 3 秒，再过 takes 才就绪，之后一直好
func startsIn(created time.Time, takes time.Duration) podLife {
	return func(now time.Time) podFace {
		up := created.Add(3 * time.Second)
		switch ready := up.Add(takes); {
		case now.Before(up):
			return podFace{phase: "Pending", state: "waiting", reason: "ContainerCreating", readySince: created}
		case now.Before(ready):
			return podFace{phase: "Running", state: "running", readySince: created}
		default:
			return running(ready)
		}
	}
}

// restartDelays 容器反复退出时 kubelet 每次重启前等多久
var restartDelays = []time.Duration{time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute}

// dies 从 first 起反复退出：每次起来跑 lives 又退出，按 kubelet 的间隔重启；起来 readyAfter 后就绪（0 = 从来没就绪过）
func dies(first time.Time, lives, readyAfter time.Duration, reason string, before podLife) podLife {
	return func(now time.Time) podFace {
		if now.Before(first) {
			return before(now)
		}
		died := first
		for n := int32(0); ; n++ {
			up := died.Add(restartDelays[min(int(n), len(restartDelays)-1)])
			again := up.Add(lives)
			face := podFace{phase: "Running", restarts: n, readySince: died, lastReason: reason, lastAt: died}
			switch {
			case now.Before(up):
				face.state, face.reason, face.event, face.message, face.eventAt = "waiting", "CrashLoopBackOff", "BackOff", "Back-off restarting failed container", now.Truncate(10*time.Second)
				return face
			case now.Before(again):
				face.state, face.restarts = "running", n+1
				if n > 0 {
					face.event, face.message, face.eventAt = "BackOff", "Back-off restarting failed container", up
				}
				if ready := up.Add(readyAfter); readyAfter > 0 && !now.Before(ready) {
					face.ready, face.readySince = true, ready
				}
				return face
			}
			died = again
		}
	}
}

// diesOnce 在 at 退出一次，过 down 又就绪，之后一直好
func diesOnce(at time.Time, down time.Duration, reason string, before podLife) podLife {
	return func(now time.Time) podFace {
		switch back := at.Add(down); {
		case now.Before(at):
			return before(now)
		case now.Before(back):
			return podFace{phase: "Running", state: "running", readySince: at, restarts: 1, lastReason: reason, lastAt: at}
		default:
			face := running(back)
			face.restarts, face.lastReason, face.lastAt = 1, reason, at
			return face
		}
	}
}

// neverPulls 拉不到镜像：第一次拉失败之后，几分钟重试一次
func neverPulls(created time.Time) podLife {
	return func(now time.Time) podFace {
		face := podFace{phase: "Pending", state: "waiting", reason: "ContainerCreating", readySince: created}
		if gone := now.Sub(created); gone >= 8*time.Second {
			face.reason, face.event, face.message, face.eventAt = "ImagePullBackOff", "Failed", "Failed to pull image: not found", created.Add(8*time.Second+gone.Truncate(5*time.Minute))
			if gone%(5*time.Minute) < 10*time.Second {
				face.reason = "ErrImagePull"
			}
		}
		return face
	}
}

// losesReady 从 at 起就绪探测一直不过，容器照常在跑
func losesReady(at time.Time, before podLife) podLife {
	return func(now time.Time) podFace {
		if now.Before(at) {
			return before(now)
		}
		return podFace{phase: "Running", state: "running", readySince: at, event: "Unhealthy", message: "Readiness probe failed: HTTP probe failed with statuscode: 503", eventAt: now.Truncate(10 * time.Second)}
	}
}

// waitsForVolume 卷要过 binds 才绑好（0 = 一直绑不上）：这之前调度不了，每次试都报一条 FailedScheduling；绑好之后照常启动
func waitsForVolume(created time.Time, binds, takes time.Duration) podLife {
	return func(now time.Time) podFace {
		bound := created.Add(binds)
		if binds > 0 && !now.Before(bound) {
			face := startsIn(bound, takes)(now)
			face.event, face.message, face.eventAt = "FailedScheduling", unboundVolume, created
			return face
		}
		return podFace{unscheduled: true, phase: "Pending", readySince: created, event: "FailedScheduling", message: unboundVolume, eventAt: created.Add(now.Sub(created).Truncate(5 * time.Minute))}
	}
}

const unboundVolume = "0/3 nodes are available: pod has unbound immediate PersistentVolumeClaims"

// scenePod 一个 Pod
type scenePod struct {
	name, node string
	rev        int
	slot       int // 第几个（先停再起的换 Pod 时沿用同一个位置）
	created    time.Time
	life       podLife
	// leaving 开始删除的时刻（给 10 秒宽限）；零 = 没在删
	leaving time.Time
}

const sceneGrace = 10 * time.Second

func (p *scenePod) gone(now time.Time) bool {
	return !p.leaving.IsZero() && !now.Before(p.leaving.Add(sceneGrace))
}

// serving 接得了请求：就绪、没在删、所在节点好着
func (w *sceneWorld) serving(p *scenePod, now time.Time) bool {
	return p.leaving.IsZero() && !w.node(p.node).markedLost(now) && p.life(now).ready
}

// addPod 快照里的一个 Pod 与 K8s 在它上面报的 Warning 事件
func (w *sceneWorld) addPod(snap *cluster.ClusterSnapshot, a *sceneApp, p *scenePod, ownerKind, owner string, now time.Time) {
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	face := p.life(now)
	ready, since := face.ready, face.readySince
	if n := w.node(p.node); n.markedLost(now) { // 节点失联：控制器只把 Pod 的就绪条件改成 False，容器状态停在最后一次报的
		ready, since = false, n.lostAt.Add(nodeGrace)
	}
	con := cluster.PodContainerDetail{Name: a.name, Image: a.image(p.rev), State: face.state, StateReason: face.reason, Ready: face.ready, RestartCount: face.restarts, Limits: map[string]string{"memory": cmp.Or(a.limits[p.rev], "512Mi")}}
	if !face.lastAt.IsZero() {
		con.LastTerminationReason, con.LastTerminationTime = face.lastReason, stamp(face.lastAt)
	}
	pod := cluster.Pod{
		Summary: cluster.PodSummary{Namespace: a.ns, Name: p.name, OwnerKind: ownerKind, OwnerName: owner, NodeName: p.node, CreatedAt: p.created},
		Status: cluster.PodStatus{Phase: face.phase, Reason: face.why, Restarts: face.restarts,
			Conditions: []cluster.PodCondition{{Type: "Ready", Status: map[bool]string{true: "True", false: "False"}[ready], LastTransitionTime: stamp(since)}}},
		Containers: []cluster.PodContainerDetail{con}, Labels: map[string]string{"app": a.name}, // 还没调度上的容器按 spec 列出，没有状态
	}
	if mib := a.memoryOf(p, face, now); mib > 0 {
		pod.Status.MemoryUsage = fmt.Sprintf("%dKi", int(mib*1024))
	}
	if face.unscheduled {
		pod.Summary.NodeName = ""
	}
	if !p.leaving.IsZero() {
		until, grace := p.leaving.Add(sceneGrace), int64(sceneGrace/time.Second)
		pod.Summary.DeletionTimestamp, pod.Summary.DeletionGracePeriodSeconds = &until, &grace
	}
	snap.Pods = append(snap.Pods, pod)
	if face.event != "" && now.Sub(face.eventAt) < time.Hour { // K8s 的事件留一小时
		snap.Events = append(snap.Events, cluster.Event{CommonMeta: model_v3.CommonMeta{Name: fmt.Sprintf("%s.%s", p.name, face.event), Namespace: a.ns, NodeName: p.node},
			Type: "Warning", Reason: face.event, Message: face.message, Source: "kubelet", InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: a.ns, Name: p.name},
			FirstTimestamp: p.created, LastTimestamp: face.eventAt, Count: 1})
	}
}
