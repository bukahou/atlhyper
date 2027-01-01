package envcheck

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// fakeWorld 几个集群的事实
type fakeWorld struct {
	facts     map[string]Facts
	probeErr  error
	asked     int
	dismissed map[int64][]string
	savedAt   time.Time
}

func (w *fakeWorld) GetSnapshot(id string) (*cluster.ClusterSnapshot, error) {
	return w.facts[id].Snapshot, nil
}

func (w *fakeWorld) ListAgents() (out []agent.AgentInfo, err error) {
	for id, f := range w.facts {
		status := agent.StatusOnline
		if !f.Online {
			status = agent.StatusOffline
		}
		out = append(out, agent.AgentInfo{ClusterID: id, Status: status})
	}
	return out, nil
}

func (w *fakeWorld) GetSignalFreshness(_ context.Context, id string) (*model.FreshnessResponse, error) {
	return w.facts[id].Freshness, nil
}

func (w *fakeWorld) ProbeStatuses(_ context.Context, id string) ([]model.ProbeHostStatus, error) {
	w.asked++
	return w.facts[id].Hosts, w.probeErr
}

func (w *fakeWorld) List(_ context.Context, userID int64, _ string) ([]string, error) {
	return w.dismissed[userID], nil
}

func (w *fakeWorld) Save(_ context.Context, userID int64, _ string, items []string, at time.Time) error {
	w.dismissed[userID], w.savedAt = append(w.dismissed[userID], items...), at
	return nil
}

func newWorld() (*fakeWorld, *Service) {
	off := k3sNginx()
	off.Online = false
	w := &fakeWorld{facts: map[string]Facts{"shop-k3s": k3sNginx(), "edge": ciliumAllOn(), "gone": off, "new": {Online: true}}, dismissed: map[int64][]string{}}
	return w, NewEnvironmentService(Sources{Store: w, Freshness: w, Probes: w, Dismissals: w}, func() time.Time { return now })
}

// 整页的回应合规格；问不到探测结果时照样出得来，那一样写不知道
func TestService_Check(t *testing.T) {
	w, s := newWorld()
	for _, id := range []string{"shop-k3s", "edge", "gone", "new"} {
		if _, err := s.Check(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	if w.asked != 2 {
		t.Errorf("问了 %d 次探测：断着的、没有快照的不该问", w.asked)
	}
	w.probeErr = errors.New("超时")
	w.facts["shop-k3s"].Snapshot.StaleKinds = []cluster.StaleKind{{Kind: "secrets", Unavailable: true}}
	w.facts["shop-k3s"].Snapshot.Environment.IngressScrapes = []cluster.IngressScrape{{Kind: cluster.IngressNginx, Failed: 1}}
	out, err := s.Check(context.Background(), "shop-k3s")
	if err != nil || !slices.ContainsFunc(out.Unknown, func(r model.EnvironmentRow) bool { return r.Key == model.EnvironmentProbes }) {
		t.Errorf("%v %+v", err, out)
	}
	body, _ := json.Marshal(out)
	contract.AssertResponse(t, http.MethodGet, "/api/v2/environment", http.StatusOK, body)
	if _, err := s.Check(context.Background(), "nope"); !errors.Is(err, ErrNoCluster) {
		t.Errorf("没有的集群：%v", err)
	}
}

// 总览那一条：有要做的才出现；说过先不管的不再提，别的照样提；没登录的人没有「先不管」；断着时不提
func TestService_Brief(t *testing.T) {
	w, s := newWorld()
	ctx := context.Background()
	notice := func(id string, user int64) string {
		out, err := s.Brief(ctx, id, user)
		if err != nil {
			t.Fatal(err)
		}
		if body, _ := json.Marshal(out); out.Notice != nil {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/environment/brief", http.StatusOK, body)
		}
		raw, _ := json.Marshal(out.Notice)
		return string(raw)
	}
	for _, tc := range []struct {
		name, cluster string
		user          int64
		want          string
	}{
		{"没登录", "shop-k3s", 0, `{"items":["ingress_requests","logs","traces"],"canDismiss":false}`},
		{"登录了", "shop-k3s", 1, `{"items":["ingress_requests","logs","traces"],"canDismiss":true}`},
		{"没有要做的", "edge", 1, `null`},
		{"断着", "gone", 1, `null`},
	} {
		if got := notice(tc.cluster, tc.user); got != tc.want {
			t.Errorf("%s：%s，应为 %s", tc.name, got, tc.want)
		}
	}
	if err := s.Dismiss(ctx, 1, "shop-k3s", []string{model.EnvironmentLogs}); err != nil || !w.savedAt.Equal(now) {
		t.Fatal(err)
	}
	if got := notice("shop-k3s", 1); got != `{"items":["ingress_requests","traces"],"canDismiss":true}` {
		t.Errorf("说过先不管的还在提：%s", got)
	}
	if got := notice("shop-k3s", 2); got != `{"items":["ingress_requests","logs","traces"],"canDismiss":true}` {
		t.Errorf("别人的不受影响：%s", got)
	}
	_ = s.Dismiss(ctx, 1, "shop-k3s", []string{model.EnvironmentIngress, model.EnvironmentTraces})
	if got := notice("shop-k3s", 1); got != `null` {
		t.Errorf("都先不管了：%s", got)
	}
	if w.asked != 0 {
		t.Errorf("总览每次打开都要取，不该去问 Station（问了 %d 次）", w.asked)
	}
	if err := s.Dismiss(ctx, 1, "shop-k3s", []string{"logs", "别的"}); !errors.Is(err, ErrInvalidItems) {
		t.Errorf("不认识的一样：%v", err)
	}
	if err := s.Dismiss(ctx, 1, "nope", []string{"logs"}); !errors.Is(err, ErrNoCluster) {
		t.Errorf("没有的集群：%v", err)
	}
}

// 三页空着时各说各的原因；有数据的不说
func TestService_Reasons(t *testing.T) {
	_, s := newWorld()
	nginx, _ := s.Brief(context.Background(), "shop-k3s", 0)
	got, _ := json.Marshal(nginx.Reasons)
	if want := `{"logs":{"text":{"code":"environment.logs.off","params":{}},"steps":true},"services":{"text":{"code":"environment.traces.none","params":{}},"steps":true},` +
		`"slo":{"text":{"code":"environment.ingress.no_metrics","params":{"kinds":["ingress-nginx"]}},"steps":true}}`; string(got) != want {
		t.Errorf("%s\n应为 %s", got, want)
	}
	if edge, _ := s.Brief(context.Background(), "edge", 0); len(edge.Reasons) != 0 {
		t.Errorf("都有数据：%+v", edge.Reasons)
	}
}

func TestService_Clusters(t *testing.T) {
	_, s := newWorld()
	out, err := s.Clusters(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"clusters": out})
	contract.AssertResponse(t, http.MethodGet, "/api/v2/environment/clusters", http.StatusOK, body)
	got := map[string]string{}
	for _, c := range out {
		got[c.ClusterID] = c.Text.Code
	}
	want := map[string]string{"edge": model.EnvRowAttention, "gone": model.EnvRowOffline, "new": model.EnvRowWaiting, "shop-k3s": model.EnvRowBoth}
	for id, code := range want {
		if got[id] != code {
			t.Errorf("%s：%s，应为 %s", id, got[id], code)
		}
	}
	if !slices.IsSortedFunc(out, func(a, b model.EnvironmentCluster) int { return cmpString(a.ClusterID, b.ClusterID) }) {
		t.Error("没有按集群排")
	}
}

func cmpString(a, b string) int {
	if a < b {
		return -1
	}
	return 1
}
