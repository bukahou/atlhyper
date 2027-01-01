package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// liveIncidents 进行中的事件、被连带对象与各起的异常信号，测试里逐轮改
type liveIncidents struct {
	list       []*aiops.Incident
	owners     map[string]string
	signals    map[string][]aiops.MemberSignal
	signalsErr error
	signalsN   int // 读过几次信号
}

func (f *liveIncidents) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return f.list, len(f.list), nil
}

func (f *liveIncidents) ActiveImpactOwners(context.Context, string) map[string]string {
	return f.owners
}

func (f *liveIncidents) GetIncidentSignals(_ context.Context, id string) ([]aiops.MemberSignal, error) {
	f.signalsN++
	return f.signals[id], f.signalsErr
}

// 与 Agent 报上来的同形：gateway 调 checkout 那一段出错（调用一侧的段，对端按 PeerOf 记被调方的主机）；
// gateway、catalog 自己收请求那一段出错（对端为空）；gateway 调 checkout 被回 404（调用方的问题）
var (
	keyGatewayCall   = apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", ErrorType: "", Operation: "POST checkout.shop.svc.cluster.local/reserve", Peer: "checkout.shop.svc.cluster.local"}
	keyGatewayServer = apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", ErrorType: "", Operation: "POST /order"}
	keyCatalogServer = apm.ErrorGroupKey{Service: "catalog", Namespace: "shop", ErrorType: "", Operation: "GET /items"}
	keyGateway404    = apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", ErrorType: "", Operation: "GET checkout.shop.svc.cluster.local/cart", Peer: "checkout.shop.svc.cluster.local", Class: apm.ErrorClassClient}
)

// peerSnap 快照里有 checkout 与 gateway 两个 K8s Service（对端按调用边同一个函数解析）
func peerSnap() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{Services: []cluster.Service{
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}},
	}}
}

func incidentOn(id, name string) *aiops.Incident {
	return &aiops.Incident{ID: id, Subject: "shop/service/" + name, SubjectNamespace: "shop", SubjectName: name}
}

// episodeService 每轮返回 current 的分组；时钟按 at
func episodeService(t *testing.T, incidents *liveIncidents, at *time.Time, current *[]apm.ErrorGroupStat) *Service {
	t.Helper()
	r := openRepo(t)
	agent := &fakeAgent{groups: inWindow(func() []apm.ErrorGroupStat { return *current })}
	s := NewErrorGroupService(r, agent, fakeAgents{}, incidents, fakeSnaps{snap: peerSnap()})
	s.now = func() time.Time { return *at }
	return s
}

func episodeIncident(t *testing.T, s *Service, k apm.ErrorGroupKey) string {
	t.Helper()
	open, found, err := s.repo.OpenEpisode(context.Background(), "c1", Fingerprint(k))
	if err != nil || !found {
		t.Fatalf("没有没结束的一回：%v", err)
	}
	return open.IncidentID
}

// 开回合时认对端：gateway 调 checkout 出错、checkout 有进行中的事件 ⇒ 挂 checkout 那一起；
// 对照：同时对上自己的事件与对端的事件时先认自己；无关的错误不挂；调用方的问题（4xx）不按对端挂
func TestEpisode_OpensWithPeerIncident(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	at := t0
	current := []apm.ErrorGroupStat{stat(keyGatewayCall, 27, t0.Add(-3*time.Minute)), stat(keyCatalogServer, 2, t0.Add(-3*time.Minute)),
		stat(keyGateway404, 6, t0.Add(-3*time.Minute))}
	incidents := &liveIncidents{list: []*aiops.Incident{incidentOn("inc-co", "checkout")}}
	s := episodeService(t, incidents, &at, &current)
	s.refreshAll()
	if got := episodeIncident(t, s, keyGatewayCall); got != "inc-co" {
		t.Errorf("调对端出错挂对端的事件：%q", got)
	}
	if got := episodeIncident(t, s, keyCatalogServer); got != "" {
		t.Errorf("无关的错误不挂：%q", got)
	}
	if got := episodeIncident(t, s, keyGateway404); got != "" {
		t.Errorf("调用方的问题（4xx）不按对端挂：%q", got)
	}

	// 自己与对端都有事件：先认自己
	at2 := t0
	current2 := []apm.ErrorGroupStat{stat(keyGatewayCall, 27, t0.Add(-3*time.Minute))}
	both := &liveIncidents{list: []*aiops.Incident{incidentOn("inc-co", "checkout"), incidentOn("inc-gw", "gateway")}}
	s2 := episodeService(t, both, &at2, &current2)
	s2.refreshAll()
	if got := episodeIncident(t, s2, keyGatewayCall); got != "inc-gw" {
		t.Errorf("同时对上自己与对端时先认自己：%q", got)
	}
}

// 开回合时认被连带：gateway 自己收请求出错，它是 checkout 那一起记下的被连带对象 ⇒ 挂那一起
func TestEpisode_OpensWithAffectedIncident(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	at := t0
	current := []apm.ErrorGroupStat{stat(keyGatewayServer, 12, t0.Add(-3*time.Minute))}
	incidents := &liveIncidents{list: []*aiops.Incident{incidentOn("inc-co", "checkout")},
		owners: map[string]string{"shop/service/gateway": "inc-co"}}
	s := episodeService(t, incidents, &at, &current)
	s.refreshAll()
	if got := episodeIncident(t, s, keyGatewayServer); got != "inc-co" {
		t.Errorf("被连带对象的错误挂到连带它的那一起：%q", got)
	}
}

// 回合进行中事件号为空、之后开了匹配的事件：补挂一次；只补空的，之后匹配到别的事件也不改已有的。
// 现状对照：24 小时内反复出现的错误沿用最早那一回（不开新的一回）
func TestEpisode_BackfillOnceWhenIncidentOpens(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	at := t0
	current := []apm.ErrorGroupStat{stat(keyGatewayCall, 3, t0.Add(-3*time.Minute))}
	incidents := &liveIncidents{}
	s := episodeService(t, incidents, &at, &current)
	s.refreshAll()
	if got := episodeIncident(t, s, keyGatewayCall); got != "" {
		t.Fatalf("开回合时没有事件：%q", got)
	}

	// 3 小时后又出现，这时 checkout 开了一起：沿用同一回，补上事件号
	at = t0.Add(3 * time.Hour)
	current = []apm.ErrorGroupStat{stat(keyGatewayCall, 27, at.Add(-3*time.Minute))}
	incidents.list = []*aiops.Incident{incidentOn("inc-co", "checkout")}
	for range 20 {
		s.refreshAll()
	}
	eps, _ := s.repo.ListEpisodes(context.Background(), "c1", Fingerprint(keyGatewayCall), 10)
	if len(eps) != 1 {
		t.Fatalf("24 小时内反复出现沿用同一回：%d 回", len(eps))
	}
	if got := episodeIncident(t, s, keyGatewayCall); got != "inc-co" {
		t.Errorf("回合进行中开了匹配的事件：补挂：%q", got)
	}

	// 之后 checkout 那起结束、gateway 自己开了一起：已有的事件号不改
	at = at.Add(time.Hour)
	current = []apm.ErrorGroupStat{stat(keyGatewayCall, 5, at.Add(-3*time.Minute))}
	incidents.list = []*aiops.Incident{incidentOn("inc-gw", "gateway")}
	for range 10 {
		s.refreshAll()
	}
	if got := episodeIncident(t, s, keyGatewayCall); got != "inc-co" {
		t.Errorf("已有事件号的回合不改：%q", got)
	}
}
