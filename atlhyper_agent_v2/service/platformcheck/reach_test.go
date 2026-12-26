package platformcheck

import (
	"strings"
	"testing"

	"AtlHyper/model_v3/cluster"
)

// 平时：每台都通，知道自己在哪台；一轮连几次有数
func TestCheck_AllFine(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3", "node-4")
	got := w.round(1)
	if got.FromNode != agentNode || !got.CheckedAt.Equal(w.now) {
		t.Errorf("从 %q 看，查完时刻 %v", got.FromNode, got.CheckedAt)
	}
	for _, n := range got.Nodes {
		if !n.NodeOK || !n.NodeKnown || n.PodsTried != 3 || n.PodsOK != 3 || n.FailStreak != 0 || n.Skip != "" {
			t.Errorf("%+v", n)
		}
	}
	// 4 台节点自己 + 每台 3 个 Pod + 4 个 API server + 2 个 DNS 的 Pod + 1 个 DNS 的 Service 地址
	if len(w.asked) != 4+12+4+3 {
		t.Errorf("一轮连了 %d 次：%v", len(w.asked), w.asked)
	}
}

// 一台节点上的 Pod 全连不上、节点本身通：连着几轮都记着，从第一轮算起；好了就清零
func TestCheck_PodNetworkOfOneNodeBroken(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	w.round(2)
	w.blocked = podsOf(2)
	first := w.now.Add(cluster.PlatformCheckInterval)
	n := nodeOf(t, w.round(3), "node-2")
	if !n.NodeOK || n.PodsTried != 3 || n.PodsOK != 0 || n.FailStreak != 3 || n.FailingSince == nil || !n.FailingSince.Equal(first) || n.LastOKAt == nil {
		t.Errorf("%+v", n)
	}
	if other := nodeOf(t, w.svc.Latest(), "node-3"); other.FailStreak != 0 || other.PodsOK != 3 {
		t.Errorf("别的节点也算进去了：%+v", other)
	}
	w.blocked = podsOf()
	if n := nodeOf(t, w.round(1), "node-2"); n.FailStreak != 0 || n.FailingSince != nil || n.PodsOK != 3 {
		t.Errorf("好了之后：%+v", n)
	}
}

// 整台不通：不数 Pod 的连续次数（那是整台的事）；它回来之后从头数
func TestCheck_WholeNodeDown(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	w.round(1)
	w.blocked = func(a string) string {
		if a == "192.168.1.2" || strings.HasPrefix(a, "10.244.2.") {
			return cluster.EndpointErrorTimeout
		}
		return ""
	}
	if n := nodeOf(t, w.round(4), "node-2"); n.NodeOK || !n.NodeKnown || n.FailStreak != 0 || n.PodsTried == 0 {
		t.Errorf("整台不通时：%+v", n)
	}
	w.blocked = podsOf(2) // 节点回来了，Pod 还没起来
	if n := nodeOf(t, w.round(1), "node-2"); n.FailStreak != 1 {
		t.Errorf("回来的第一轮：%+v", n)
	}
}

// kubelet 端口从来连不上（防火墙、托管集群）：说不知道，不当成节点不通；Pod 照样数
func TestCheck_KubeletNeverReachable(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	kubelet := func(a string) bool { return a == "192.168.1.2" }
	w.blocked = func(a string) string {
		if kubelet(a) {
			return cluster.EndpointErrorTimeout
		}
		return ""
	}
	if n := nodeOf(t, w.round(4), "node-2"); n.NodeKnown || n.NodeOK || n.FailStreak != 0 || n.PodsOK != 3 {
		t.Errorf("%+v", n)
	}
	w.blocked = func(a string) string {
		if kubelet(a) {
			return cluster.EndpointErrorTimeout
		}
		return podsOf(2)(a)
	}
	if n := nodeOf(t, w.round(3), "node-2"); n.FailStreak != 3 {
		t.Errorf("Pod 不通了：%+v", n)
	}
}

// 从没连上过的目标不当成坏了：没有能当目标的、有但一次都没连上过，分开说
func TestCheck_NeverConnected(t *testing.T) {
	w := full(t, "node-1", "node-2")
	w.nodes = append(w.nodes, "node-3", "node-4")
	w.add("data", "queue", "node-3", httpProbe()) // 策略不让连
	w.blocked = podsOf(3)
	got := w.round(6)
	if n := nodeOf(t, got, "node-3"); n.Skip != cluster.PlatformSkipNeverConnected || n.PodsTried != 0 || n.FailStreak != 0 || n.LastOKAt != nil {
		t.Errorf("node-3：%+v", n)
	}
	if n := nodeOf(t, got, "node-4"); n.Skip != cluster.PlatformSkipNoTarget || n.FailStreak != 0 {
		t.Errorf("node-4：%+v", n)
	}
}

// Agent 启动时那台已经坏着：同样的工作负载在别的节点上连得上，照样判得出，不会一直停在「不知道」
func TestCheck_AlreadyBrokenWhenAgentStarts(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	w.blocked = podsOf(2)
	if n := nodeOf(t, w.round(3), "node-2"); n.FailStreak != 3 || n.PodsTried != 3 || n.LastOKAt != nil {
		t.Errorf("%+v", n)
	}
}

// 给一个命名空间加一条网络策略：别的命名空间的还通，不算；几轮之后不再拿它当依据，换别的
func TestCheck_NewPolicyOnOneNamespace(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	for _, n := range w.nodes {
		w.add("extra", "spare", n, httpProbe())
	}
	w.round(2)
	shop := map[string]bool{}
	for _, p := range w.pods {
		if p.Summary.Namespace == "shop" {
			shop[p.Status.PodIP+":8080"] = true
		}
	}
	w.blocked = func(a string) string {
		if shop[a] {
			return cluster.EndpointErrorTimeout
		}
		return ""
	}
	for _, n := range w.round(1).Nodes {
		if n.FailStreak != 0 || n.PodsTried != 3 || n.PodsOK != 2 {
			t.Errorf("加策略之后：%+v", n)
		}
	}
	for _, n := range w.round(4).Nodes {
		if n.PodsTried != 3 || n.PodsOK != 3 {
			t.Errorf("几轮之后该换别的目标：%+v", n)
		}
	}
}

// 集群里能连的只有一个命名空间，它加了策略：分不清是策略还是坏了，说不知道
func TestCheck_PolicyWithOnlyOneNamespace(t *testing.T) {
	w := newWorld(t, "node-1", "node-2", "node-3")
	for _, n := range w.nodes {
		w.add("shop", "checkout", n, httpProbe())
		w.add("shop", "cart", n, httpProbe())
	}
	w.round(2)
	w.blocked = podsOf(1, 2, 3)
	for _, n := range w.round(4).Nodes {
		if n.Skip != cluster.PlatformSkipOneNamespace || n.PodsTried != 0 || n.FailStreak != 0 {
			t.Errorf("%+v", n)
		}
	}
	// 只有一台不通、别的节点上同一个命名空间连得上：是那台的事
	w.blocked = podsOf()
	w.round(1)
	w.blocked = podsOf(3)
	if n := nodeOf(t, w.round(3), "node-3"); n.FailStreak != 3 || n.PodsTried != 2 {
		t.Errorf("%+v", n)
	}
}

// 发布时目标 Pod 换掉：旧的连不上一轮、换成新的，不算坏
func TestCheck_TargetReplaced(t *testing.T) {
	w := full(t, "node-1", "node-2")
	w.round(2)
	for i := range w.pods {
		if w.pods[i].Summary.NodeName == "node-2" {
			w.pods[i].Status.PodIP = "10.244.2.9" + w.pods[i].Status.PodIP[len(w.pods[i].Status.PodIP)-1:]
		}
	}
	if n := nodeOf(t, w.round(1), "node-2"); n.PodsTried != 3 || n.PodsOK != 3 || n.FailStreak != 0 {
		t.Errorf("全部换新之后的第一轮：%+v", n)
	}
}

// 能当目标的：kubelet 用 HTTP / TCP 探的端口，已就绪、不用宿主机网络、不在删除；三个分在不同命名空间，先挑 HTTP 的
func TestPick(t *testing.T) {
	w := newWorld(t, "node-1", "node-2")
	add := func(ns, name string, probe *cluster.Probe, edit func(*cluster.Pod)) {
		p := w.add(ns, name, "node-2", probe)
		if edit != nil {
			edit(p)
		}
	}
	deleting := w.now
	add("a", "tls", &cluster.Probe{Type: "httpGet", Port: 8443, Scheme: "HTTPS"}, nil)
	add("b", "exec", &cluster.Probe{Type: "exec"}, nil)
	add("c", "none", nil, nil)
	add("d", "elsewhere", &cluster.Probe{Type: "httpGet", Port: 80, Host: "example.com"}, nil)
	add("e", "host", httpProbe(), func(p *cluster.Pod) { p.Spec.HostNetwork = true })
	add("f", "unready", httpProbe(), func(p *cluster.Pod) { p.Status.Conditions[0].Status = "False" })
	add("g", "leaving", httpProbe(), func(p *cluster.Pod) { p.Summary.DeletionTimestamp = &deleting })
	add("h", "db", &cluster.Probe{Type: "tcpSocket", Port: 3306}, nil)
	add("shop", "one", httpProbe(), nil)
	add("shop", "two", httpProbe(), nil)
	add("web", "page", httpProbe(), nil)
	w.svc.UpdateTargets(w.snapshot())
	picks := w.svc.reach.pick(w.svc.inputs.Load(), w.now)["node-2"]
	var names []string
	for _, p := range picks {
		names = append(names, p.workload)
	}
	if got := strings.Join(names, " "); got != "shop/ReplicaSet/one-rs:8080 web/ReplicaSet/page-rs:8080 h/ReplicaSet/db-rs:3306" {
		t.Errorf("挑出 %s", got)
	}
}

// 一台节点上能试的只有一个应用，它新加了按标签选的策略；同一个命名空间的另一个应用在别的节点上连得上：
// 不能说成那台节点的 Pod 网络断了
func TestCheck_PolicyOnOneApp(t *testing.T) {
	w := newWorld(t, "node-1", "node-2", "node-3")
	w.add("shop", "web", "node-1", httpProbe())
	w.add("shop", "api", "node-2", httpProbe())
	w.add("shop", "web", "node-3", httpProbe())
	w.round(3)
	w.blocked = podsOf(2)
	if n := nodeOf(t, w.round(4), "node-2"); n.Skip != cluster.PlatformSkipOneWorkload || n.PodsTried != 0 || n.FailStreak != 0 {
		t.Errorf("%+v", n)
	}
	// 同一个应用在别的节点上连得上：是那台的事
	w.blocked = podsOf()
	w.round(1)
	w.blocked = podsOf(3)
	if n := nodeOf(t, w.round(3), "node-3"); n.FailStreak != 3 || n.PodsTried != 1 {
		t.Errorf("%+v", n)
	}
	// 那台上两个应用一起不通：不是哪一个应用的策略
	w.blocked = podsOf()
	w.add("shop", "cart", "node-2", httpProbe())
	w.round(2)
	w.blocked = podsOf(2)
	if n := nodeOf(t, w.round(3), "node-2"); n.FailStreak != 3 || n.PodsTried != 2 {
		t.Errorf("%+v", n)
	}
}

// 节点本身连着几轮不通：单独数，回来就清零；从没连上过的不数
func TestCheck_NodeFailStreak(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	w.blocked = func(a string) string {
		if a == "192.168.1.3" {
			return cluster.EndpointErrorTimeout
		}
		return ""
	}
	w.round(1)
	first := w.now.Add(cluster.PlatformCheckInterval)
	w.blocked = func(a string) string {
		if a == "192.168.1.2" || a == "192.168.1.3" {
			return cluster.EndpointErrorTimeout
		}
		return podsOf(2)(a)
	}
	got := w.round(3)
	if n := nodeOf(t, got, "node-2"); n.NodeFailStreak != 3 || n.NodeFailingSince == nil || !n.NodeFailingSince.Equal(first) || n.FailStreak != 0 {
		t.Errorf("%+v", n)
	}
	if n := nodeOf(t, got, "node-3"); n.NodeFailStreak != 0 || n.NodeKnown {
		t.Errorf("从没连上过的：%+v", n)
	}
	w.blocked = podsOf()
	if n := nodeOf(t, w.round(1), "node-2"); n.NodeFailStreak != 0 || n.NodeFailingSince != nil {
		t.Errorf("%+v", n)
	}
}
