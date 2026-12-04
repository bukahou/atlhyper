package source

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

type fakeProbeStatuses map[string][]model.ProbeHostStatus

func (f fakeProbeStatuses) ProbeStatuses(_ context.Context, clusterID string) ([]model.ProbeHostStatus, error) {
	return f[clusterID], nil
}

func probeRow(clusterID, host, check string) *database.NotifyAlert {
	return &database.NotifyAlert{Fingerprint: alert.ProbeFingerprint(clusterID, host, check), Source: string(alert.SourceProbe), ClusterID: clusterID, Status: "firing"}
}

// fakeSnapshots 集群 → 快照里的对外域名；不在表里的集群还没有快照
type fakeSnapshots map[string][]string

func (f fakeSnapshots) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	hosts, ok := f[clusterID]
	if !ok {
		return nil, nil
	}
	snap := &cluster.ClusterSnapshot{}
	for _, h := range hosts {
		snap.Routes = append(snap.Routes, cluster.HostRoute{Host: h, Backends: []string{"shop/web"}})
	}
	return snap, nil
}

func runProbeCheck(t *testing.T, statuses []model.ProbeHostStatus, firing []*database.NotifyAlert, enabled func(model.DetectorKey) bool) []alert.Alert {
	t.Helper()
	return runProbeCheckWithRoutes(t, statuses, fakeSnapshots{"prod": {"shop.example.com"}}, firing, enabled)
}

func runProbeCheckWithRoutes(t *testing.T, statuses []model.ProbeHostStatus, snaps fakeSnapshots, firing []*database.NotifyAlert, enabled func(model.DetectorKey) bool) []alert.Alert {
	t.Helper()
	sub := &fakeSubmitter{}
	agents := &fakeAgents{agents: []agentmodel.AgentInfo{
		{ClusterID: "prod", Status: agentmodel.StatusOnline},
		{ClusterID: "gone", Status: agentmodel.StatusOffline},
	}}
	src := NewProbeSource(agents, fakeProbeStatuses{"prod": statuses, "gone": {{Host: "x.example.com", Known: true, Down: true}}},
		snaps, &fakeFiringAlerts{rows: firing}, sub, ProbeConfig{Enabled: enabled})
	src.check()
	return sub.alerts
}

func TestProbeSource(t *testing.T) {
	down := model.ProbeHostStatus{Host: "shop.example.com", Known: true, Down: true, ConsecutiveFailures: 3, FailAfter: 3, LastErrorType: "dns"}
	up := model.ProbeHostStatus{Host: "shop.example.com", Known: true}
	expiring := model.ProbeHostStatus{Host: "shop.example.com", Known: true, CertKnown: true, CertExpiring: true, CertDaysLeft: 5}
	renewed := model.ProbeHostStatus{Host: "shop.example.com", Known: true, CertKnown: true, CertDaysLeft: 80}

	got := runProbeCheck(t, []model.ProbeHostStatus{down}, nil, nil)
	if len(got) != 1 || got[0].Status != alert.StatusFiring || got[0].Severity != alert.SeverityCritical ||
		got[0].Label(alert.LabelSubject) != "shop.example.com" || got[0].Detail(alert.DetailProbeError) != "dns" {
		t.Fatalf("打不开：触发（离线集群不判）：%+v", got)
	}
	if got := runProbeCheck(t, []model.ProbeHostStatus{down}, []*database.NotifyAlert{probeRow("prod", "shop.example.com", alert.ProbeCheckUnreachable)}, nil); len(got) != 0 {
		t.Errorf("已在持续时不重复：%+v", got)
	}
	if got := runProbeCheck(t, []model.ProbeHostStatus{up}, []*database.NotifyAlert{probeRow("prod", "shop.example.com", alert.ProbeCheckUnreachable)}, nil); len(got) != 1 || got[0].Status != alert.StatusResolved {
		t.Errorf("打得开了：结束：%+v", got)
	}
	if got := runProbeCheck(t, []model.ProbeHostStatus{{Host: "shop.example.com"}}, []*database.NotifyAlert{probeRow("prod", "shop.example.com", alert.ProbeCheckUnreachable)}, nil); len(got) != 0 {
		t.Errorf("没有探测结果：不当成恢复：%+v", got)
	}
	got = runProbeCheck(t, []model.ProbeHostStatus{expiring}, nil, nil)
	if len(got) != 1 || got[0].Severity != alert.SeverityMedium || got[0].Detail(alert.DetailCertDaysLeft) != "5" {
		t.Errorf("证书快到期：%+v", got)
	}
	if got := runProbeCheck(t, []model.ProbeHostStatus{renewed}, []*database.NotifyAlert{probeRow("prod", "shop.example.com", alert.ProbeCheckCertExpiring)}, nil); len(got) != 1 || got[0].Status != alert.StatusResolved {
		t.Errorf("续期了：结束：%+v", got)
	}

	off := func(k model.DetectorKey) bool { return k != model.DetectorProbeUnreachable }
	if got := runProbeCheck(t, []model.ProbeHostStatus{down}, nil, off); len(got) != 0 {
		t.Errorf("关掉「从外面打不开」：不触发：%+v", got)
	}
	if got := runProbeCheck(t, []model.ProbeHostStatus{up}, []*database.NotifyAlert{probeRow("prod", "shop.example.com", alert.ProbeCheckUnreachable)}, off); len(got) != 1 {
		t.Errorf("关着时已在持续的照常结束：%+v", got)
	}
}

// 域名从路由里删掉、不再探测：它持续中的告警发一次结束；还在探测的不受影响
func TestProbeSource_ResolvesRemovedHost(t *testing.T) {
	removed := probeRow("prod", "old.example.com", alert.ProbeCheckUnreachable)
	removed.Details = map[string]string{alert.DetailProbeHost: "old.example.com", alert.DetailProbeCheck: alert.ProbeCheckUnreachable}
	kept := probeRow("prod", "shop.example.com", alert.ProbeCheckUnreachable)
	kept.Details = map[string]string{alert.DetailProbeHost: "shop.example.com", alert.DetailProbeCheck: alert.ProbeCheckUnreachable}
	got := runProbeCheck(t, []model.ProbeHostStatus{{Host: "shop.example.com", Known: true, Down: true}}, []*database.NotifyAlert{removed, kept}, func(model.DetectorKey) bool { return true })
	if len(got) != 1 || got[0].Fingerprint != removed.Fingerprint || got[0].Status != alert.StatusResolved {
		t.Errorf("只结束删掉的那个域名的告警：%+v", got)
	}
}

// 探测结果暂时一条都查不到（采集断、Agent 的出口失败）：域名还在路由里，持续中的告警不结束；
// 不在路由里、也没有探测结果的才按删掉结束；还没有快照（不知道路由）时不判删除
func TestProbeSource_NoResultsButStillRouted(t *testing.T) {
	row := func(host, check string) *database.NotifyAlert {
		r := probeRow("prod", host, check)
		r.Details = map[string]string{alert.DetailProbeHost: host, alert.DetailProbeCheck: check}
		return r
	}
	down, cert := row("shop.example.com", alert.ProbeCheckUnreachable), row("shop.example.com", alert.ProbeCheckCertExpiring)
	gone := row("old.example.com", alert.ProbeCheckUnreachable)
	all := func(model.DetectorKey) bool { return true }

	if got := runProbeCheckWithRoutes(t, nil, fakeSnapshots{"prod": {"Shop.Example.com"}}, []*database.NotifyAlert{down, cert}, all); len(got) != 0 {
		t.Errorf("没有探测结果、域名还在路由里：两条都不结束：%+v", got)
	}
	got := runProbeCheckWithRoutes(t, nil, fakeSnapshots{"prod": {"shop.example.com"}}, []*database.NotifyAlert{down, gone}, all)
	if len(got) != 1 || got[0].Fingerprint != gone.Fingerprint || got[0].Status != alert.StatusResolved {
		t.Errorf("只结束不在路由里的那个：%+v", got)
	}
	if got := runProbeCheckWithRoutes(t, nil, fakeSnapshots{}, []*database.NotifyAlert{down, gone}, all); len(got) != 0 {
		t.Errorf("还没有快照：不判删除：%+v", got)
	}
}
