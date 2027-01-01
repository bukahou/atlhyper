package repo_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 计划内的中断：列表能只列、能不列、不给就都列；个数、恢复时长、复发、最常出问题的对象、等复盘都不含它们；转成正常故障后全都算
func TestIncident_Expected(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 1, 5, 3, 0, 0, 0, time.UTC)
	until := t0.Add(10 * time.Minute)
	for _, inc := range []*database.AIOpsIncident{
		{ID: "normal", Subject: "shop/deployment/api"},
		{ID: "planned-1", Subject: "shop/ingress/web", ExpectedKind: "rollout", ExpectedRef: "shop/deployment/web@7", ExpectedLabel: "web", ExpectedUntil: &until},
		{ID: "planned-2", Subject: "shop/ingress/web", ExpectedKind: "rollout", ExpectedRef: "shop/deployment/web@8", ExpectedLabel: "web", ExpectedUntil: &until},
	} {
		inc.ClusterID, inc.State, inc.Severity, inc.StartedAt, inc.CreatedAt = "c1", "recovery", "critical", t0, t0
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	// planned-1 复发过；几起都已关闭：normal 断了 600 秒，计划内的各 60 秒
	if err := db.AIOpsIncident.RecordRecurrence(ctx, "planned-1", "warning", &database.AIOpsIncidentTimeline{IncidentID: "planned-1", Timestamp: t0, EventType: "recurred", Detail: "{}"}); err != nil {
		t.Fatal(err)
	}
	for id, seconds := range map[string]int{"normal": 600, "planned-1": 60, "planned-2": 60} {
		if err := db.AIOpsIncident.Resolve(ctx, id, t0.Add(time.Hour), "recovered"); err != nil {
			t.Fatal(err)
		}
		if err := db.AIOpsIncident.SetAnomalyDuration(ctx, id, t0.Add(time.Duration(seconds)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(opts database.AIOpsIncidentQueryOpts) []string {
		t.Helper()
		opts.ClusterID = "c1"
		list, err := db.AIOpsIncident.List(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := db.AIOpsIncident.Count(ctx, opts); err != nil || n != len(list) {
			t.Fatalf("个数与列表一致：%d %d %v", n, len(list), err)
		}
		out := make([]string, len(list))
		for i, inc := range list {
			out[i] = inc.ID
		}
		slices.Sort(out)
		return out
	}
	pending := database.AIOpsIncidentQueryOpts{PostmortemPending: true, PostmortemPendingStatuses: []string{"none", "draft"}, PostmortemRequiredSeverities: []string{"critical"}}
	check := func(step string, normal, planned []string) {
		t.Helper()
		for name, c := range map[string]struct {
			opts database.AIOpsIncidentQueryOpts
			want []string
		}{
			"不给 = 都列": {database.AIOpsIncidentQueryOpts{}, []string{"normal", "planned-1", "planned-2"}},
			"不列计划内的":  {database.AIOpsIncidentQueryOpts{Expected: database.ExpectedExclude}, normal},
			"只列计划内的":  {database.AIOpsIncidentQueryOpts{Expected: database.ExpectedOnly}, planned},
			"等复盘":     {pending, normal},
		} {
			if got := ids(c.opts); !slices.Equal(got, c.want) {
				t.Errorf("%s %s：%v，要 %v", step, name, got, c.want)
			}
		}
	}
	stats := func() (*database.AIOpsIncidentStatsRaw, []database.AIOpsRootCauseCount) {
		t.Helper()
		s, err := db.AIOpsIncident.GetIncidentStats(ctx, "c1", t0.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		top, err := db.AIOpsIncident.TopRootCauses(ctx, "c1", t0.Add(-time.Hour), 10)
		if err != nil {
			t.Fatal(err)
		}
		return s, top
	}

	check("计划内", []string{"normal"}, []string{"planned-1", "planned-2"})
	if s, top := stats(); s.TotalIncidents != 1 || s.MTTR != 600 || s.RecurringCount != 0 || s.BySeverity["critical"] != 1 || s.ByState["stable"] != 1 || len(top) != 1 {
		t.Errorf("统计不含计划内的：%+v %+v", s, top)
	}

	overdue := t0.Add(3 * time.Minute)
	if err := db.AIOpsIncident.MarkExpectedOverdue(ctx, "planned-1", overdue); err != nil {
		t.Fatal(err)
	}
	check("转了一起", []string{"normal", "planned-1"}, []string{"planned-2"})
	if s, top := stats(); s.TotalIncidents != 2 || s.MTTR != 330 || s.RecurringCount != 1 || len(top) != 2 {
		t.Errorf("转成正常故障后算进统计：%+v %+v", s, top)
	}

	later := t0.Add(20 * time.Minute)
	if err := db.AIOpsIncident.SetExpected(ctx, "planned-2", "shop/deployment/web@9", "web, api", later); err != nil {
		t.Fatal(err)
	}
	got, err := db.AIOpsIncident.GetByID(ctx, "planned-2")
	if err != nil || got.ExpectedKind != "rollout" || got.ExpectedRef != "shop/deployment/web@9" || got.ExpectedLabel != "web, api" || got.ExpectedUntil == nil || !got.ExpectedUntil.Equal(later) || got.ExpectedOverdueAt != nil {
		t.Errorf("改过起止读得回来：%+v %v", got, err)
	}
	if got, err := db.AIOpsIncident.GetByID(ctx, "planned-1"); err != nil || got.ExpectedOverdueAt == nil || !got.ExpectedOverdueAt.Equal(overdue) || got.IsExpected() {
		t.Errorf("转的时刻读得回来：%+v %v", got, err)
	}
}

// 还没恢复时：计划内的不算进行中、也不算没人认领（不需要认领），转成正常故障的都算；恢复观察中的本来就不算
func TestIncidentStats_ExpectedNotActive(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 1, 5, 3, 0, 0, 0, time.UTC)
	until, overdue := t0.Add(10*time.Minute), t0.Add(3*time.Minute)
	for _, c := range []struct {
		id, state string
		planned   bool
		overdue   *time.Time
	}{
		{id: "normal-warning", state: "warning"},
		{id: "normal-incident", state: "incident"},
		{id: "normal-recovery", state: "recovery"},
		{id: "planned-warning", state: "warning", planned: true},
		{id: "planned-incident", state: "incident", planned: true},
		{id: "planned-recovery", state: "recovery", planned: true},
		{id: "planned-overdue", state: "incident", planned: true, overdue: &overdue},
	} {
		inc := &database.AIOpsIncident{ID: c.id, ClusterID: "c1", Subject: "shop/ingress/web", State: c.state, Severity: "critical", StartedAt: t0, CreatedAt: t0}
		if c.planned {
			inc.ExpectedKind, inc.ExpectedRef, inc.ExpectedLabel, inc.ExpectedUntil = "rollout", "shop/deployment/web@7", "web", &until
		}
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
		if c.overdue != nil {
			if err := db.AIOpsIncident.MarkExpectedOverdue(ctx, c.id, *c.overdue); err != nil {
				t.Fatal(err)
			}
		}
	}
	s, err := db.AIOpsIncident.GetIncidentStats(ctx, "c1", t0.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if s.ActiveIncidents != 3 || s.TotalIncidents != 4 || s.ByState["warning"] != 1 || s.ByState["incident"] != 2 || s.ByState["recovery"] != 1 {
		t.Errorf("进行中 = 两起正常的 + 一起转过的：%+v", s)
	}
	for expected, want := range map[string][]string{"": {"normal-incident", "normal-warning", "planned-overdue"}, database.ExpectedOnly: {}} {
		list, err := db.AIOpsIncident.List(ctx, database.AIOpsIncidentQueryOpts{ClusterID: "c1", Unowned: true, Expected: expected})
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, inc := range list {
			got = append(got, inc.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("没人认领的（expected=%q）：%v，要 %v", expected, got, want)
		}
	}
}
