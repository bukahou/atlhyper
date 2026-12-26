package grouping

import (
	"testing"
	"time"
)

// affectedOnly 引擎外（告警条件、自带检测）开的事件：只能挂到别人下面
func affectedOnly(c Candidate) Candidate {
	c.AffectedOnly = true
	return c
}

// 入口（自带检测开的）在网关工作负载出问题之后开立：沿 入口 → 转发到 → 服务 → 选中 → Pod 挂到网关那起下面
func TestGroup_AffectedOnlyUnderWorkloadRoot(t *testing.T) {
	g := testGraph(
		[3]string{"shop/ingress/gateway", "shop/service/gateway", "routes_to"},
		[3]string{"shop/service/gateway", "shop/pod/gateway-1", "selects"},
	)
	links := Group([]Candidate{
		cand("inc-gw", "shop/deployment/gateway", 0, 0.5, "shop/pod/gateway-1"),
		affectedOnly(cand("inc-entry", "shop/ingress/gateway", 40*time.Second, 0.7, "shop/ingress/gateway")),
	}, g)
	link, ok := links["inc-entry"]
	if !ok || link.RootIncidentID != "inc-gw" {
		t.Fatalf("入口应挂到网关那起下面: %+v", links)
	}
	if len(link.Path) != 3 || link.Path[1].Edge != "routes_to" || link.Path[2].EntityKey != "shop/pod/gateway-1" {
		t.Errorf("路径不对: %+v", link.Path)
	}
}

// 它比网关早开立：只要网关开始不晚于它 + StartSkew 照样挂；早过这个时间差就不挂（与状态机的事件同一条规则）
func TestGroup_AffectedOnlyStartSkew(t *testing.T) {
	g := testGraph(
		[3]string{"shop/ingress/gateway", "shop/service/gateway", "routes_to"},
		[3]string{"shop/service/gateway", "shop/pod/gateway-1", "selects"},
	)
	within := Group([]Candidate{
		cand("inc-gw", "shop/deployment/gateway", StartSkew, 0.5, "shop/pod/gateway-1"),
		affectedOnly(cand("inc-entry", "shop/ingress/gateway", 0, 0.7, "shop/ingress/gateway")),
	}, g)
	if within["inc-entry"].RootIncidentID != "inc-gw" {
		t.Errorf("源头晚开始不超过 StartSkew 时应挂: %+v", within)
	}
	beyond := Group([]Candidate{
		cand("inc-gw", "shop/deployment/gateway", StartSkew+time.Second, 0.5, "shop/pod/gateway-1"),
		affectedOnly(cand("inc-entry", "shop/ingress/gateway", 0, 0.7, "shop/ingress/gateway")),
	}, g)
	if len(beyond) != 0 {
		t.Errorf("源头晚开始超过 StartSkew 时不挂: %+v", beyond)
	}
}

// 永远不当源头：别的事件依赖可达到它、它又更早，也不挂到它下面（阳性对照：同样的形状换成状态机的事件就挂）
func TestGroup_AffectedOnlyNeverRoot(t *testing.T) {
	g := testGraph(
		[3]string{"shop/service/api", "shop/ingress/edge", "calls"},
	)
	candidates := []Candidate{
		cand("inc-edge", "shop/ingress/edge", 0, 0.9, "shop/ingress/edge"),
		cand("inc-api", "shop/service/api", time.Minute, 0.4, "shop/service/api"),
	}
	if links := Group(candidates, g); links["inc-api"].RootIncidentID != "inc-edge" {
		t.Fatalf("阳性对照：状态机的事件应当源头: %+v", links)
	}
	candidates[0] = affectedOnly(candidates[0])
	if links := Group(candidates, g); len(links) != 0 {
		t.Errorf("只能当受影响的一方，不应有事件挂到它下面: %+v", links)
	}
}

// 与状态机的事件同一个主体（成员重叠）：不抢成员的归属，状态机那起照样当得了源头
func TestGroup_AffectedOnlySharedMemberKeepsOwner(t *testing.T) {
	g := testGraph(
		[3]string{"shop/ingress/gateway", "shop/service/gateway", "routes_to"},
	)
	links := Group([]Candidate{
		cand("inc-svc", "shop/service/gateway", 0, 0.6, "shop/service/gateway"),
		cand("inc-ing", "shop/ingress/gateway", 10*time.Second, 0.3, "shop/ingress/gateway"),
		affectedOnly(cand("inc-entry", "shop/service/gateway", 20*time.Second, 0.7, "shop/service/gateway")),
	}, g)
	if links["inc-ing"].RootIncidentID != "inc-svc" {
		t.Errorf("同一个成员上还有引擎外的事件时，状态机那起仍应是源头: %+v", links)
	}
	if _, ok := links["inc-entry"]; ok {
		t.Errorf("同一个主体上的两起不互相挂: %+v", links)
	}
}

// 入口后面的服务好一阵没人用，它的调用边都闲着：探测打不开时照样顺着找得到下游坏的那个。
// 还有别的调用在用、只有这一条闲着的，说明早就不调它了，不走
func TestGroup_AffectedOnlyThroughRestingService(t *testing.T) {
	for _, tc := range []struct {
		name  string
		other bool // 这个服务另有一条在用的调用
		want  string
	}{{"都闲着", false, "inc-pay"}, {"别的调用在用", true, ""}} {
		g := testGraph(
			[3]string{"shop/ingress/web", "shop/service/web", "routes_to"},
			[3]string{"shop/service/web", "shop/service/pay", "calls"},
			[3]string{"shop/service/web", "shop/service/cart", "calls"},
			[3]string{"shop/service/pay", "shop/pod/pay-1", "selects"},
		)
		for _, edge := range g.Edges {
			edge.Idle = edge.Type == "calls" && !(tc.other && edge.To == "shop/service/cart")
		}
		g.RebuildIndex()
		links := Group([]Candidate{
			cand("inc-pay", "shop/deployment/pay", 0, 0.5, "shop/pod/pay-1"),
			affectedOnly(cand("inc-entry", "shop/ingress/web", 40*time.Second, 0.7, "shop/ingress/web")),
		}, g)
		if got := links["inc-entry"].RootIncidentID; got != tc.want {
			t.Errorf("%s：挂到 %q，应是 %q", tc.name, got, tc.want)
		}
	}
}
