package platformcheck

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/cluster"
)

// 还没有快照、还没查完第一轮：不是「没有这一段」，而是「还没查过」
func TestLatest_BeforeFirstRound(t *testing.T) {
	w := full(t, "node-1", "node-2")
	w.svc.CheckOnce(context.Background())
	if got := w.svc.Latest(); got == nil || !got.CheckedAt.IsZero() || got.StartedAt.IsZero() || len(w.asked) != 0 {
		t.Errorf("得到 %+v，问了 %v", got, w.asked)
	}
}

// 每个 API server、每个 DNS 的 Pod 各一条，带在哪台、不带地址；慢也算不正常，没权限不算
func TestCheck_Endpoints(t *testing.T) {
	w := full(t, "node-1", "node-2", "node-3")
	w.etcd = map[string]repository.Attempt{
		"192.168.1.1:6443": {OK: true, LatencyMs: 1490},
		"192.168.1.2:6443": {ErrorType: cluster.EndpointErrorForbidden},
	}
	w.dns = map[string]repository.Attempt{"10.244.2.200:5353": {ErrorType: cluster.EndpointErrorTimeout, LatencyMs: 2000}}
	first := w.now.Add(cluster.PlatformCheckInterval)
	got := w.round(3)
	if len(got.Etcd) != 3 || got.Etcd[0].Target != "node-1" || got.Etcd[0].BadStreak != 3 || !got.Etcd[0].BadSince.Equal(first) ||
		got.Etcd[1].BadStreak != 0 || got.Etcd[1].LastOKAt != nil || got.Etcd[2].BadStreak != 0 || got.Etcd[2].LastOKAt == nil {
		t.Errorf("etcd：%+v", got.Etcd)
	}
	if len(got.DNS) != 3 || got.DNS[1].Target != "coredns-node-2" || got.DNS[1].Node != "node-2" || got.DNS[1].BadStreak != 3 ||
		got.DNS[2].Kind != cluster.EndpointDNSService || !got.DNS[2].OK {
		t.Errorf("DNS：%+v", got.DNS)
	}
}

// 别的集群没有这些东西：说没有什么可查，不当成坏了
func TestCheck_NothingToAsk(t *testing.T) {
	w := full(t, "node-1", "node-2")
	snap := w.snapshot()
	snap.Services = nil
	w.svc.UpdateTargets(snap)
	w.svc.CheckOnce(context.Background())
	if got := w.svc.Latest(); got.EtcdSkip != cluster.PlatformSkipNoEndpoints || got.DNSSkip != cluster.PlatformSkipNoEndpoints || len(got.Etcd)+len(got.DNS) != 0 {
		t.Errorf("%+v", got)
	}
	w.svc.options.Resolver = Resolver{}
	w.svc.UpdateTargets(w.snapshot())
	w.svc.CheckOnce(context.Background())
	if got := w.svc.Latest(); got.DNSSkip != cluster.PlatformSkipNoClusterDomain {
		t.Errorf("认不出集群域名时：%q", got.DNSSkip)
	}
}

// K8s 的列表采不到（API server / etcd 出事时）：接着查上一次采全的那些，不把要查谁忘了；太久了按现在的来
func TestUpdateTargets_KeepsLastCompleteOnes(t *testing.T) {
	w := full(t, "node-1", "node-2")
	collectedAt := w.now
	w.round(1)
	w.pods, w.stale = nil, []cluster.StaleKind{{Kind: cluster.StaleKindPods, LastSuccessAt: collectedAt, Unavailable: true}}
	if n := nodeOf(t, w.round(5), "node-2"); n.PodsTried != 3 {
		t.Errorf("采不到 Pod 时：%+v", n)
	}
	if n := nodeOf(t, w.round(20), "node-2"); n.Skip != cluster.PlatformSkipNoTarget {
		t.Errorf("太久之后：%+v", n)
	}
}

// 查到一半停机：马上返回，半轮的结果不要；对方一直不答：到了一轮的时限就收，没查完的不算不通
func TestCheckOnce_StopsInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := full(t, "node-1", "node-2")
		before := w.round(1)
		w.hang = make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(time.Second); cancel() }()
		begin := time.Now()
		w.svc.CheckOnce(ctx)
		if took := time.Since(begin); took > 2*time.Second || w.svc.Latest() != before {
			t.Errorf("停机用了 %v，结果换了没有：%v", took, w.svc.Latest() != before)
		}
		begin = time.Now()
		w.svc.CheckOnce(context.Background())
		if took := time.Since(begin); took != roundTimeout {
			t.Errorf("一轮用了 %v", took)
		}
		if got := w.svc.Latest(); len(got.Etcd)+len(got.DNS) != 0 {
			t.Errorf("没查完的也列出来了：%+v %+v", got.Etcd, got.DNS)
		}
	})
}

func TestParseResolver(t *testing.T) {
	got := parseResolver(strings.NewReader("search shop.svc.k8s.example svc.k8s.example k8s.example lan\nnameserver 10.96.0.10\noptions ndots:5\n"))
	if got.ClusterDomain != "k8s.example" || len(got.Servers) != 1 || got.Servers[0] != "10.96.0.10" {
		t.Errorf("%+v", got)
	}
	if got := parseResolver(strings.NewReader("nameserver 192.168.1.1\nsearch lan\n")); got.ClusterDomain != "" {
		t.Errorf("不在集群里：%+v", got)
	}
}
