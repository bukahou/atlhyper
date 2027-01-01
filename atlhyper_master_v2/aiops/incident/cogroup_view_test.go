package incident

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 列表：折叠视图里一组只列代表，代表带上组里各起；平铺时各起都在、都带上组（不带组员）
func TestGetIncidents_CoGroupFolded(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	for _, id := range []string{"inc-a", "inc-b", "inc-c"} {
		if err := repo.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "incident", Severity: "high",
			Subject: "_cluster/host/" + id + ".example.com", StartedAt: at, CreatedAt: at, Source: database.IncidentSourceDetector, DetectorKey: "probe_unreachable", DetectorTarget: id + ".example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	s.ApplyCoGroup(ctx, "inc-a", []string{"inc-a", "inc-b", "inc-c"})

	folded, total, err := s.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Grouped: true, Limit: 10})
	if err != nil || total != 1 || len(folded) != 1 {
		t.Fatalf("折叠视图只列代表：%v total=%d %+v", err, total, folded)
	}
	g := folded[0].CoGroup
	if g == nil || !g.Representative || g.Size != 3 || len(g.Members) != 3 || g.Members[0].IncidentID != "inc-a" {
		t.Fatalf("代表带上组里各起：%+v", g)
	}
	// 没有存下「出了什么事」的旧事件按证据写：组里各起也写得出是哪个网址
	if err := repo.UpsertSignal(ctx, &database.AIOpsIncidentSignal{IncidentID: "inc-b", EntityKey: "_cluster/host/inc-b.example.com", Metric: "probe.consecutive_failures", LastSeen: at, MaxScore: 0.8, Reason: "probe.consecutive_failures"}); err != nil {
		t.Fatal(err)
	}
	described, _, err := s.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Grouped: true, Described: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if w := described[0].CoGroup.Members[1].What; w == nil || w.Kind != aiops.WhatUnreachable || w.Host != "inc-b.example.com" {
		t.Errorf("组里的一起：%+v", w)
	}
	flat, _, err := s.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Limit: 10})
	if err != nil || len(flat) != 3 {
		t.Fatalf("平铺：%v %d", err, len(flat))
	}
	for _, inc := range flat {
		if inc.CoGroup == nil || inc.CoGroup.ID != "inc-a" || len(inc.CoGroup.Members) != 0 {
			t.Errorf("平铺时每起带上组、不带组员：%s %+v", inc.ID, inc.CoGroup)
		}
	}
}

// 事件页要的「还没好的在前」传得到库：早开了几天、还没好的排在后来已经好了的前面
func TestGetIncidents_ActiveFirst(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	for i, state := range []string{"incident", "stable"} {
		id, began := "inc-"+state, at.Add(time.Duration(i)*48*time.Hour)
		if err := repo.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: state, Severity: "high", Subject: "shop/service/" + id, StartedAt: began, CreatedAt: began}); err != nil {
			t.Fatal(err)
		}
	}
	for first, want := range map[bool]string{true: "inc-incident", false: "inc-stable"} {
		list, _, err := s.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Limit: 10, ActiveFirst: first})
		if err != nil || len(list) != 2 || list[0].ID != want {
			t.Errorf("还没好的在前 %v：%v %+v", first, err, list)
		}
	}
}

// 一个原因弄坏一片的：同一个应用的工作负载、服务算一个，入口算它背后坏了的那个；各处毛病一不一样一起给出
func TestCoGroup_AppsAndAlike(t *testing.T) {
	happened := func(h aiops.Happened) string { return aiops.HappenedRecord{Latest: &h}.JSON() }
	crash := func(reason string) string {
		return happened(aiops.Happened{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: reason}})
	}
	row := func(subject, what string) *database.AIOpsIncident {
		return &database.AIOpsIncident{ID: subject, CoGroupID: "g", State: "incident", Subject: subject, CoGroupRule: "together:", HappenedJSON: what}
	}
	entry := row("shop/ingress/web", happened(aiops.Happened{Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "web.example.com"}, Behind: &aiops.EntryBehind{Subject: "shop/deployment/cart"}}))
	entry.DetectorTarget = "web.example.com"
	rows := []*database.AIOpsIncident{row("shop/deployment/cart", crash("NotReady")), row("shop/service/cart@prod", crash("NotReady")), row("pay/deployment/billing", crash("NotReady")), entry, row("_cluster/logs/global", "")}
	s, _ := openSQLiteStore(t)
	if g := s.coGroupOf(context.Background(), "g", "g", rows, false); g.Apps != 2 || !g.Alike || g.Size != 5 {
		t.Errorf("得 %+v", g)
	}
	rows[2].HappenedJSON = crash("ImagePullBackOff")
	if g := s.coGroupOf(context.Background(), "g", "g", rows, false); g.Alike {
		t.Error("一个没就绪、一个拉不到镜像，不是同一类")
	}
	for _, r := range rows {
		r.CoGroupRule = ""
	}
	if g := s.coGroupOf(context.Background(), "g", "g", rows, false); g.Apps != 0 || !g.Alike {
		t.Errorf("别的几种组不数、不分：%+v", g)
	}
}

// 坏过几次：一周、最近一天各几次；和别处一起坏、合成一件的那几次不算它自己的
func TestTroubledTimes(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	for i, one := range []struct {
		ago  time.Duration
		rule string
	}{{time.Hour, ""}, {5 * time.Hour, ""}, {6 * time.Hour, "together:"}, {50 * time.Hour, ""}, {9 * 24 * time.Hour, ""}} {
		if err := repo.CreateIncident(ctx, &database.AIOpsIncident{ID: string(rune('a' + i)), ClusterID: "c1", State: "stable", Severity: "high", Subject: "shop/deployment/cart", StartedAt: now.Add(-one.ago), CreatedAt: now.Add(-one.ago)}); err != nil {
			t.Fatal(err)
		}
		if one.rule != "" {
			s.ApplyCoGroupRule(ctx, string(rune('a'+i)), one.rule)
		}
	}
	times, recent, err := s.TroubledTimes(ctx, "c1", "shop/deployment/cart", now.Add(-7*24*time.Hour), now.Add(-24*time.Hour))
	if err != nil || times != 3 || recent != 2 {
		t.Errorf("一周 %d 次、最近一天 %d 次：%v", times, recent, err)
	}
}
