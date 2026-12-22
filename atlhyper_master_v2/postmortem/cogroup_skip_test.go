package postmortem

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/model"
)

// incidentSet 按事件号给详情的假引擎
type incidentSet map[string]*aiops.IncidentDetail

func (s incidentSet) GetIncidentDetail(_ context.Context, id string) *aiops.IncidentDetail {
	return s[id]
}

// releaseGroup 一次 7 个服务的发布：代表 rel-0（最早开立）与 6 个组员，严重度都是 high、累计异常 15 分钟（不是很快恢复）；
// 另有一起不在组里的 solo。库里也建好这几起（恢复观察中），用来数「等复盘」
func releaseGroup(t *testing.T, db *database.DB) incidentSet {
	t.Helper()
	ctx := context.Background()
	set := incidentSet{}
	g := &aiops.IncidentCoGroup{ID: "rel-0", Size: 7, Kind: model.CoGroupKindRelease}
	for i := 0; i < 7; i++ {
		id := fmt.Sprintf("rel-%d", i)
		g.Members = append(g.Members, aiops.IncidentLinkRef{IncidentID: id, Severity: "high", State: aiops.StateRecovery})
	}
	add := func(id string, group *aiops.IncidentCoGroup) {
		d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: id, ClusterID: "c1", State: aiops.StateRecovery, Severity: "high",
			Subject: "shop/deployment/" + id, StartedAt: t0, CreatedAt: t0, DurationS: 900}}
		d.ActiveSeconds = 900
		if group != nil {
			view := *group
			view.Representative = id == group.ID
			d.CoGroup = &view
		}
		set[id] = d
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: string(aiops.StateRecovery),
			Severity: "high", Subject: d.Subject, StartedAt: t0, CreatedAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 7; i++ {
		add(fmt.Sprintf("rel-%d", i), g)
	}
	add("solo", nil)
	return set
}

func cogroupService(t *testing.T, set incidentSet, db *database.DB, dr *fakeDrafter) *Service {
	t.Helper()
	s := NewPostmortemService(Deps{Repo: db.Postmortems, Incidents: set, Deliveries: &fakeDeliveries{}, Users: fakeUsers{}, Drafter: dr, Level: fakeLevel{level: 1}})
	s.now = func() time.Time { return t0.Add(time.Hour) }
	t.Cleanup(s.Stop)
	return s
}

func recoverIncident(s *Service, id string) {
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: id, ReachedIncident: true})
	s.wg.Wait()
}

func pendingIDs(t *testing.T, db *database.DB) map[string]bool {
	t.Helper()
	list, err := db.AIOpsIncident.List(context.Background(), database.AIOpsIncidentQueryOpts{ClusterID: "c1", PostmortemPending: true,
		PostmortemPendingStatuses: model.PostmortemPendingStatuses, PostmortemRequiredSeverities: model.PostmortemRequiredFor})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, inc := range list {
		out[inc.ID] = true
	}
	return out
}

func openCoGroupDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

// 一次 7 个服务的发布：6 个组员进恢复观察后都标「不需要」（原因码：同组已有代表的复盘），不再算进等复盘，也不调模型；
// 代表照常自动起草、仍在等复盘（有稿等确认）。对照：不在组里的照旧自动起草、在等复盘里
func TestPostmortem_CoGroupMembersSkipped(t *testing.T) {
	db := openCoGroupDB(t)
	set := releaseGroup(t, db)
	dr := &fakeDrafter{}
	s := cogroupService(t, set, db, dr)
	for i := 0; i < 7; i++ {
		recoverIncident(s, fmt.Sprintf("rel-%d", i))
	}
	recoverIncident(s, "solo")
	for i := 1; i < 7; i++ {
		id := fmt.Sprintf("rel-%d", i)
		p, err := s.Get(context.Background(), id)
		if err != nil || p.Status != model.PostmortemSkipped || p.AutoSkipped == nil ||
			*p.AutoSkipped != (model.PostmortemAutoSkip{Reason: model.PostmortemSkipCoGroupRepresentative}) || p.GroupedWith != "rel-0" {
			t.Errorf("%s：组员标不需要、原因码是同组已有代表：%+v %v", id, p, err)
		}
	}
	if dr.calls != 2 {
		t.Errorf("只起草代表与不在组里的那起：calls=%d", dr.calls)
	}
	pending := pendingIDs(t, db)
	if len(pending) != 2 || !pending["rel-0"] || !pending["solo"] {
		t.Errorf("等复盘只剩代表与不在组里的：%v", pending)
	}
}

// 已有复盘记录（有稿）的组员不动；同一次发布里比代表更重的组员不算在代表那一起，照旧不起草、留在等复盘
func TestPostmortem_CoGroupMemberExceptions(t *testing.T) {
	db := openCoGroupDB(t)
	set := releaseGroup(t, db)
	if err := db.Postmortems.Save(context.Background(), &database.IncidentPostmortem{IncidentID: "rel-1", ClusterID: "c1", Status: model.PostmortemDraft,
		SectionsJSON: "{}", ItemsJSON: "[]", UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	set["rel-2"].Severity = "critical"
	dr := &fakeDrafter{}
	s := cogroupService(t, set, db, dr)
	recoverIncident(s, "rel-1")
	recoverIncident(s, "rel-2")
	if p, _ := s.Get(context.Background(), "rel-1"); p.Status != model.PostmortemDraft || p.AutoSkipped != nil {
		t.Errorf("已有稿的组员不动：%+v", p)
	}
	if p, _ := s.Get(context.Background(), "rel-2"); p.Status != model.PostmortemNone || p.AutoSkipped != nil || dr.calls != 0 {
		t.Errorf("比代表更重的组员照旧不起草、等复盘：%+v calls=%d", p, dr.calls)
	}
	if pending := pendingIDs(t, db); !pending["rel-1"] || !pending["rel-2"] {
		t.Errorf("这两起仍在等复盘：%v", pending)
	}
}

// 别的种类的组（同一时刻、副本、节点）：组员同样标不需要，不看严重度
func TestPostmortem_CoGroupKindsAllCovered(t *testing.T) {
	for _, kind := range []string{model.CoGroupKindSimultaneous, model.CoGroupKindReplicas, model.CoGroupKindNode} {
		d := quickDetail(900)
		d.Severity = "critical"
		d.CoGroup = &aiops.IncidentCoGroup{ID: "inc-rep", Size: 3, Kind: kind,
			Members: []aiops.IncidentLinkRef{{IncidentID: "inc-rep", Severity: "high"}}}
		dr := &fakeDrafter{}
		s, _ := newService(t, d, dr, 1)
		recovered(s, false)
		if p, _ := s.Get(context.Background(), "inc-1"); p.Status != model.PostmortemSkipped || p.AutoSkipped == nil ||
			p.AutoSkipped.Reason != model.PostmortemSkipCoGroupRepresentative || dr.calls != 0 {
			t.Errorf("%s：组员标不需要：%+v calls=%d", kind, p, dr.calls)
		}
	}
}

// 计划内的中断恢复后标「不需要」（原因是计划内），不调模型、不在等复盘里；同样严重的正常故障照旧起草
func TestPostmortem_ExpectedSkipped(t *testing.T) {
	db := openCoGroupDB(t)
	set := releaseGroup(t, db)
	dr := &fakeDrafter{}
	s := cogroupService(t, set, db, dr)
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "solo", ReachedIncident: true,
		Expected: &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Label: "solo", Until: t0}})
	s.wg.Wait()
	pm, err := s.Get(context.Background(), "solo")
	if err != nil {
		t.Fatal(err)
	}
	if pm.Status != model.PostmortemSkipped || pm.AutoSkipped == nil || pm.AutoSkipped.Reason != model.PostmortemSkipExpected {
		t.Errorf("标不需要、原因是计划内：%s %+v", pm.Status, pm.AutoSkipped)
	}
	if dr.calls != 0 || pendingIDs(t, db)["solo"] {
		t.Errorf("不调模型（%d 次）、不算进等复盘", dr.calls)
	}
}
