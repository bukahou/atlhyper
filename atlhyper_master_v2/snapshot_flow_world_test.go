package atlhyper_master_v2

import (
	"fmt"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// flowApp 一个工作负载此刻的样子；快照按它现拼
type flowApp struct {
	ns, name, node string
	replicas       int32
	// crashing 容器反复内存超限；unready 没就绪（容器本身没出错）；since 从什么时候起
	crashing, unready bool
	since             time.Time
	// gone 对象删掉了
	gone bool
	// failing 每 1000 次请求里失败几次；calls 它调用的服务
	failing int64
	calls   []string
	// revision 镜像标签；argoApp / commit / syncedAt 最近一次由 Argo CD 同步带来的发布；recreate 停旧起新
	revision        int
	argoApp, commit string
	syncedAt        time.Time
	recreate        bool
	restartedAt     string
	// healsOnRestart 重启就好
	healsOnRestart bool
}

func (a *flowApp) crash(now time.Time) { a.crashing, a.since = true, now }
func (a *flowApp) breakUp(now time.Time) {
	a.unready, a.since = true, now
}
func (a *flowApp) heal(now time.Time) {
	a.crashing, a.unready, a.failing, a.since = false, false, 0, now
}

func (a *flowApp) generation() int64 {
	g := int64(a.revision + 1)
	if a.restartedAt != "" {
		g++
	}
	return g
}

// release 由 Argo CD 同步带来的一次发布
func (a *flowApp) release(app, commit string, now time.Time) {
	a.revision++
	a.argoApp, a.commit, a.syncedAt = app, commit, now
}

// flowCluster 一个集群：各工作负载、节点，与它的 Agent（进程标识、序号）
type flowCluster struct {
	held    bool // 这一轮拼的快照还在路上
	id, run string
	seq     uint64
	born    time.Time
	nodes   []string
	// downNodes 不就绪的节点与从什么时候起
	downNodes map[string]time.Time
	apps      []*flowApp
	// silent Agent 停报；mute 执行了指令而不回报结果
	silent, mute bool
	// extra 快照拼好之后再加上的（集群底层的检查、磁盘等）；nil = 没有
	extra func(snap *cluster.ClusterSnapshot, now time.Time)
}

func (c *flowCluster) app(name string) *flowApp {
	for _, a := range c.apps {
		if a.name == name {
			return a
		}
	}
	panic("没有这个工作负载：" + name)
}

// lost 节点不就绪之后过一轮，上面的 Pod 才标成没就绪
func (c *flowCluster) lost(node string, now time.Time) (time.Time, bool) {
	at, down := c.downNodes[node]
	return at, down && now.Sub(at) >= 5*time.Second
}

func (c *flowCluster) snapshot(now time.Time) *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{ClusterID: c.id, FetchedAt: now, AgentRunID: c.run, SnapshotSeq: c.seq,
		HPAs: []cluster.HorizontalPodAutoscaler{}, OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{CallerSide: true, CallerK8s: true}}}
	for _, n := range c.nodes {
		status, since := "True", c.born
		if at, down := c.downNodes[n]; down {
			status, since = "False", at
		}
		snap.Nodes = append(snap.Nodes, cluster.Node{Summary: cluster.NodeSummary{Name: n, Ready: status},
			Conditions: []cluster.NodeCondition{{Type: "Ready", Status: status, LastTransitionTime: since}}})
	}
	argo := map[string]*cluster.ArgoApp{}
	for i, a := range c.apps {
		if a.gone {
			continue
		}
		c.addApp(snap, a, i, now)
		if a.argoApp != "" && argo[a.argoApp] == nil {
			done := a.syncedAt.Add(5 * time.Second)
			argo[a.argoApp] = &cluster.ArgoApp{Namespace: "argocd", Name: a.argoApp, AutoSync: true,
				Syncs: []cluster.ArgoSync{{StartedAt: a.syncedAt, FinishedAt: &done, Revision: a.commit, Automated: true}}}
			snap.ArgoApps = append(snap.ArgoApps, *argo[a.argoApp])
		}
	}
	if c.extra != nil {
		c.extra(snap, now)
	}
	return snap
}

func (c *flowCluster) addApp(snap *cluster.ClusterSnapshot, a *flowApp, index int, now time.Time) {
	_, nodeDown := c.lost(a.node, now)
	ready := a.replicas
	if a.crashing || a.unready || nodeDown {
		ready = 0
	}
	replicas, image := a.replicas, fmt.Sprintf("registry.example.com/%s:1.0.%d", a.name, a.revision)
	rs := fmt.Sprintf("%s-rs%d", a.name, a.revision)
	labels := map[string]string{"app": a.name}
	strategy := "RollingUpdate"
	if a.recreate {
		strategy = "Recreate"
	}
	d := cluster.Deployment{
		Summary: cluster.DeploymentSummary{UID: fmt.Sprintf("00000000-0000-0000-0000-%012d", index+1), Generation: a.generation(), Name: a.name, Namespace: a.ns, Strategy: strategy,
			Replicas: replicas, Updated: replicas, Ready: ready, Available: ready, Unavailable: replicas - ready, CreatedAt: c.born},
		Spec:     cluster.DeploymentSpec{Replicas: &replicas, Selector: &cluster.LabelSelector{MatchLabels: labels}, Strategy: &cluster.DeploymentStrategy{Type: strategy}},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: image, Limits: map[string]string{"memory": "512Mi"}}}},
		Status:   cluster.DeploymentStatus{ObservedGeneration: a.generation(), Replicas: replicas, UpdatedReplicas: replicas, ReadyReplicas: ready, AvailableReplicas: ready, UnavailableReplicas: replicas - ready},
		Labels:   map[string]string{},
	}
	if a.restartedAt != "" {
		d.Template.Annotations = map[string]string{"kubectl.kubernetes.io/restartedAt": a.restartedAt}
	}
	if a.argoApp != "" {
		d.Annotations = map[string]string{"argocd.argoproj.io/tracking-id": fmt.Sprintf("%s:apps/Deployment:%s/%s", a.argoApp, a.ns, a.name)}
		at := a.syncedAt
		d.FieldManagers = []cluster.FieldManager{{Manager: "argocd-controller", Operation: "Apply", Time: &at}}
	}
	snap.Deployments = append(snap.Deployments, d)
	snap.ReplicaSets = append(snap.ReplicaSets, cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: a.ns, Name: rs, OwnerKind: "Deployment", OwnerName: a.name},
		Replicas: replicas, ReadyReplicas: ready, AvailableReplicas: ready})
	snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: a.ns, Name: a.name, Type: "ClusterIP"}, Selector: labels})
	for i := range int(replicas) {
		snap.Pods = append(snap.Pods, c.pod(a, fmt.Sprintf("%s-%d", rs, i), rs, image, ready > 0, now))
		if a.crashing {
			snap.Events = append(snap.Events, cluster.Event{CommonMeta: model_v3.CommonMeta{Name: fmt.Sprintf("%s-%d.evt", rs, i), Namespace: a.ns, NodeName: a.node}, Type: "Warning", Reason: "BackOff",
				Message: "Back-off restarting failed container", Source: "kubelet", InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: a.ns, Name: fmt.Sprintf("%s-%d", rs, i)},
				FirstTimestamp: a.since, LastTimestamp: now.Truncate(time.Minute), Count: int32(now.Sub(a.since)/time.Minute) + 1})
		}
	}
	svc := apm.APMService{Namespace: a.ns, Name: a.name, Environment: "prod", K8sNamespace: a.ns, WorkloadKind: "Deployment", WorkloadName: a.name,
		SpanCount: 1000, ErrorCount: a.failing, SuccessRate: 1 - float64(a.failing)/1000, RPS: 1, P99Ms: 20, LatestSpanUnixNano: now.UnixNano()}
	snap.OTel.APMServices = append(snap.OTel.APMServices, svc)
	id := func(name string) string { return a.ns + "/" + name + "@prod" }
	snap.OTel.APMTopology.Nodes = append(snap.OTel.APMTopology.Nodes, apm.TopologyNode{Id: id(a.name), Name: a.name, Namespace: a.ns, Environment: "prod", Type: "service"})
	for _, callee := range a.calls {
		snap.OTel.APMTopology.Edges = append(snap.OTel.APMTopology.Edges, apm.TopologyEdge{Source: id(a.name), Target: id(callee), CallCount: 1000})
		snap.OTel.APMTopology.CallerEdges = append(snap.OTel.APMTopology.CallerEdges, apm.CallerEdge{Namespace: a.ns, Service: a.name, Environment: "prod", K8sNamespace: a.ns,
			PeerHost: callee + "." + a.ns + ".svc.cluster.local", Calls: 1000, Errors: a.failing})
	}
}

func (c *flowCluster) pod(a *flowApp, name, rs, image string, ready bool, now time.Time) cluster.Pod {
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	con := cluster.PodContainerDetail{Name: "app", Image: image, State: "running", Ready: ready}
	since := c.born
	if !a.since.IsZero() {
		since = a.since
	}
	if at, down := c.lost(a.node, now); down {
		since = at
	}
	restarts := int32(0)
	if a.crashing {
		restarts = int32(now.Sub(a.since)/time.Minute) + 1
		con.State, con.StateReason, con.RestartCount = "waiting", "CrashLoopBackOff", restarts
		con.LastTerminationReason, con.LastTerminationTime = "OOMKilled", stamp(now.Truncate(time.Minute))
	}
	return cluster.Pod{
		Summary: cluster.PodSummary{Namespace: a.ns, Name: name, OwnerKind: "ReplicaSet", OwnerName: rs, NodeName: a.node, CreatedAt: c.born},
		Status: cluster.PodStatus{Phase: "Running", Restarts: restarts,
			Conditions: []cluster.PodCondition{{Type: "Ready", Status: map[bool]string{true: "True", false: "False"}[ready], LastTransitionTime: stamp(since)}}},
		Containers: []cluster.PodContainerDetail{con}, Labels: map[string]string{"app": a.name},
	}
}
