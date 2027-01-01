package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 库里按旧分法记下的一种错误（分法版本低于现在的）：分法变了以后没再出现时，条件读不到（不是 0），名目与详情都标出来；
// 按现在的分法又出现了，就按新的分法记、恢复正常
func TestRegrouped_OldSchemeKind(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	var current []apm.ErrorGroupStat
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: current, ServiceRequests: map[string]int64{}}
	}}
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()

	// 旧分法记下的一种：直接写库（分法版本 0）
	keyLegacy := apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Operation: "HTTP POST"}
	fpLegacy := Fingerprint(keyLegacy)
	if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: fpLegacy, Service: "gateway", Namespace: "shop",
		Operation: "HTTP POST", FirstSeen: t0.Add(-48 * time.Hour), LastSeen: t0.Add(-24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	fpNow := Fingerprint(keyTimeout)
	current = []apm.ErrorGroupStat{stat(keyTimeout, 2, t0)}
	for i := 0; i <= 6; i++ {
		s.now = func() time.Time { return t0.Add(time.Duration(i) * time.Minute) }
		s.refreshAll()
		current = nil
	}

	got, ok, err := s.RecentErrorCount(ctx, "c1", fpLegacy, 5*time.Minute)
	if err != nil || ok || !got.Regrouped {
		t.Fatalf("旧分法的一种没再出现：读不到并标出分法变了，不是 0：%+v ok=%v err=%v", got, ok, err)
	}
	if got, ok, _ := s.RecentErrorCount(ctx, "c1", fpNow, 5*time.Minute); !ok || got.Count != 0 || got.Regrouped {
		t.Errorf("现在的分法记下的一种这段时间没出现：照样是 0：%+v %v", got, ok)
	}
	if b, found, _ := s.GroupBrief(ctx, "c1", fpLegacy); !found || !b.Regrouped {
		t.Errorf("名目标出按旧分法记的：%+v %v", b, found)
	}
	if b, found, _ := s.GroupBrief(ctx, "c1", fpNow); !found || b.Regrouped {
		t.Errorf("现在的分法记下的不标：%+v %v", b, found)
	}

	// 详情：这段时间一次都查不到时标出「按旧的分法记的」
	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fpLegacy, From: t0.Add(-time.Hour), To: t0, CanReadContent: true})
	if err != nil || !d.Regrouped || !d.Quiet {
		t.Fatalf("旧分法的详情查不到：标出来：%+v err=%v", d, err)
	}
	d, err = s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fpNow, From: t0.Add(-time.Hour), To: t0.Add(10 * time.Minute), CanReadContent: true})
	if err != nil || d.Regrouped {
		t.Fatalf("现在的分法不标：%+v err=%v", d, err)
	}

	// 按现在的分法又出现了：记成现在的分法，恢复读数
	current = []apm.ErrorGroupStat{stat(keyLegacy, 4, t0.Add(7*time.Minute))}
	s.now = func() time.Time { return t0.Add(9 * time.Minute) }
	s.refreshAll()
	got, ok, _ = s.RecentErrorCount(ctx, "c1", fpLegacy, 5*time.Minute)
	if !ok || got.Regrouped || got.Count != 4 {
		t.Errorf("又出现后照常读：%+v %v", got, ok)
	}
	if b, _, _ := s.GroupBrief(ctx, "c1", fpLegacy); b.Regrouped {
		t.Errorf("又出现后不再标旧分法")
	}
}

// Agent 是旧版（结果里没有分法版本）时记下的种类不当成现在的分法
func TestRegrouped_OldAgentResult(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{oldScheme: true, groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{stat(keyTimeout, 1, t0)}, ServiceRequests: map[string]int64{}}
	}}
	s, _ := newTestService(t, agent, t0)
	s.refreshAll()
	if b, found, _ := s.GroupBrief(context.Background(), "c1", Fingerprint(keyTimeout)); !found || !b.Regrouped {
		t.Errorf("旧版 Agent 给的种类：标成不是现在的分法：%+v %v", b, found)
	}
}
