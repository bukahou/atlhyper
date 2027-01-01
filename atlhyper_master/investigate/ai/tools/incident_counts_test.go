package tools

import (
	"context"
	"encoding/json"
	"maps"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/testtools"
)

// countFixture 进行中的四起，按「看得到、名单里、看得到、名单里」排；查询层的分页与排除照真实的口径（fixturePages）
func countFixture() *questionFixture {
	f := newQuestionFixture()
	f.incidents = nil
	for i, ns := range []string{"shop", "tools-x", "shop", "tools-x"} {
		f.incidents = append(f.incidents, &aiops.Incident{ID: "inc-" + string(rune('a'+i)), State: aiops.StateIncident, Severity: "high",
			Subject: ns + "/deployment/app-" + string(rune('a'+i)), SubjectNamespace: ns})
	}
	return f
}

func hiddenCtx(ns ...string) context.Context {
	return toolkit.WithInvocation(context.Background(), &toolkit.Invocation{Hidden: testtools.List{Namespaces: ns}})
}

// 有不交给 AI 的事件时，进行中的总数是看得到的 2 起，不随条数上限变（1 / 2 / 4）；列出的不超过上限
func TestRecentIncidents_CountIndependentOfLimit(t *testing.T) {
	f := countFixture()
	d := Deps{Incidents: fixturePages{f}}
	for _, limit := range []int{4, 2, 1} {
		out, err := recentIncidents(hiddenCtx("tools-x"), d, "c1", recentIncidentsParams{Phase: phaseActive, Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Counts    map[string]int `json:"counts"`
			Total     int            `json:"total"`
			Showing   int            `json:"showing"`
			Truncated bool           `json:"truncated"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if got.Counts[phaseActive] != 2 || got.Total != 2 {
			t.Errorf("limit %d：counts = %v total = %d，要进行中 2 起", limit, got.Counts, got.Total)
		}
		if want := min(limit, 2); got.Showing != want || got.Truncated != (want < 2) {
			t.Errorf("limit %d：showing = %d truncated = %v", limit, got.Showing, got.Truncated)
		}
	}
	// 阳性对照：名单为空时 4 起都算
	out, _ := recentIncidents(context.Background(), d, "c1", recentIncidentsParams{Phase: phaseActive, Limit: 1})
	var all struct {
		Counts map[string]int `json:"counts"`
	}
	_ = json.Unmarshal([]byte(out), &all)
	if all.Counts[phaseActive] != 4 {
		t.Errorf("名单为空时进行中 4 起：%v", all.Counts)
	}
}

// 计划内的中断：counts 与事件页一样不算它们，另在 expectedCounts 里给；列表照常列出、带 expected，total 与列出的对得上。
// 转成正常故障的算回 counts
func TestRecentIncidents_ExpectedCountedApart(t *testing.T) {
	overdue := time.Date(2026, 1, 5, 3, 20, 0, 0, time.UTC)
	planned := &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: "每周重启"}
	f := newQuestionFixture()
	f.incidents = []*aiops.Incident{
		{ID: "inc-planned", State: aiops.StateIncident, Subject: "shop/ingress/web", Expected: planned},
		{ID: "inc-overdue", State: aiops.StateIncident, Subject: "shop/ingress/api", Expected: &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, OverdueAt: &overdue}},
		{ID: "inc-recovering", State: aiops.StateRecovery, Subject: "shop/ingress/cart", Expected: planned},
		{ID: "inc-closed-planned", State: aiops.StateStable, Subject: "shop/ingress/pay", Expected: planned},
		{ID: "inc-closed", State: aiops.StateStable, Subject: "shop/deployment/pay"},
	}
	for _, c := range []struct {
		phase          string
		limit          int
		total, showing int
		truncated      bool
	}{{"", 10, 3, 3, false}, {phaseActive, 1, 2, 1, true}, {phaseRecovering, 10, 1, 1, false}, {phaseClosed, 10, 2, 2, false}} {
		out, err := recentIncidents(context.Background(), Deps{Incidents: fixturePages{f}}, "c1", recentIncidentsParams{Phase: c.phase, Limit: c.limit})
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Counts         map[string]int   `json:"counts"`
			ExpectedCounts map[string]int   `json:"expectedCounts"`
			Incidents      []map[string]any `json:"incidents"`
			Total          int              `json:"total"`
			Showing        int              `json:"showing"`
			Truncated      bool             `json:"truncated"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if want := map[string]int{phaseActive: 1, phaseRecovering: 0, phaseClosed: 1}; !maps.Equal(got.Counts, want) {
			t.Errorf("阶段 %q：counts = %v，要 %v（不含计划内的）", c.phase, got.Counts, want)
		}
		if want := map[string]int{phaseActive: 1, phaseRecovering: 1, phaseClosed: 1}; !maps.Equal(got.ExpectedCounts, want) {
			t.Errorf("阶段 %q：expectedCounts = %v，要 %v", c.phase, got.ExpectedCounts, want)
		}
		if got.Total != c.total || got.Showing != c.showing || len(got.Incidents) != c.showing || got.Truncated != c.truncated {
			t.Errorf("阶段 %q：total %d showing %d（列出 %d）truncated %v，要 %+v", c.phase, got.Total, got.Showing, len(got.Incidents), got.Truncated, c)
		}
	}
}

// 事件汇总：与页面同一个函数，按提问人的时区切天、按名单去掉；交给 AI 的就是那一份
func TestIncidentsOverview_SameAsPageFunction(t *testing.T) {
	src := &recordingOverview{ov: &model.IncidentsOverview{TZ: "Asia/Tokyo", Last7d: 98, Active: 2}}
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	ctx := toolkit.WithInvocation(context.Background(), &toolkit.Invocation{Hidden: testtools.List{Namespaces: []string{"tools-x"}}, TimeZone: tokyo})
	out, err := incidentsOverview(ctx, Deps{IncidentsOverview: src}, "c1", time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var got model.IncidentsOverview
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Last7d != 98 || got.Active != 2 {
		t.Fatalf("交给 AI 的不是那一份：%s %v", out, err)
	}
	if src.loc != tokyo || len(src.exclude) != 1 || src.exclude[0] != "tools-x" {
		t.Errorf("时区 %v 排除 %v：要提问人的时区与名单", src.loc, src.exclude)
	}
	// 没有调用者时区时按 UTC（与页面没给时区时同一个缺省）
	if _, err := incidentsOverview(context.Background(), Deps{IncidentsOverview: src}, "c1", time.Now()); err != nil || src.loc != time.UTC {
		t.Errorf("缺省时区 %v %v", src.loc, err)
	}
}

type recordingOverview struct {
	ov      *model.IncidentsOverview
	loc     *time.Location
	exclude []string
}

func (r *recordingOverview) GetIncidentsOverviewExcluding(_ context.Context, _ string, loc *time.Location, _ time.Time, exclude []string) (*model.IncidentsOverview, error) {
	r.loc, r.exclude = loc, exclude
	return r.ov, nil
}

// 复发过的事件：行里带累计异常秒数（与事件页同一个数）与段数；没复发过的不带（与以前一样）
func TestIncidentRow_ActiveSecondsForRecurred(t *testing.T) {
	recurred := &aiops.Incident{ID: "inc-r", State: aiops.StateIncident, Subject: "shop/deployment/web", Recurrence: 7,
		IncidentEpisodes: aiops.IncidentEpisodes{Episodes: 8, ActiveSeconds: 49 * 60}}
	row := incidentRow(recurred)
	if row["activeSeconds"] != int64(49*60) || row["segments"] != 8 {
		t.Errorf("复发过的行：%v", row)
	}
	if _, ok := incidentRow(&aiops.Incident{ID: "inc-s", State: aiops.StateIncident, Subject: "shop/deployment/web"})["activeSeconds"]; ok {
		t.Error("没复发过的不带 activeSeconds")
	}
}

// 失联关闭的复发事件：不给累计异常的数，给 endUnknown
func TestIncidentRow_LostClosedNoActiveSeconds(t *testing.T) {
	lost := &aiops.Incident{ID: "inc-l", State: aiops.StateStable, CloseReason: aiops.CloseReasonStale, Subject: "shop/deployment/web", Recurrence: 2,
		IncidentEpisodes: aiops.IncidentEpisodes{Episodes: 3, EndUnknown: true}}
	row := incidentRow(lost)
	if _, ok := row["activeSeconds"]; ok || row["endUnknown"] != true || row["segments"] != 3 {
		t.Errorf("失联关闭的行：%v", row)
	}
}
