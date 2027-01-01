package query

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var tokyo = time.FixedZone("Asia/Tokyo", 9*3600)

// 按天分段：看的人的时区算哪一天；一天不分在两页里，翻到头每一行正好出现一次
func TestListChangeRows_ByDayPagesEndAtADay(t *testing.T) {
	const releases = 200 // 每 20 分钟一次，跨三天多
	q := NewChangeQuery(releaseEvents(releases, 3), &fakeCommands{}, &fakeUsers{})
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-100 * time.Hour), To: tq.Add(time.Hour), Limit: 7, Zone: tokyo}
	seen, days := map[string]bool{}, map[string]bool{}
	for {
		page, err := q.ListChangeRows(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Rows) != 0 || len(page.Days) == 0 {
			t.Fatalf("按天分段时行都在 days 里：%d 行、%d 天", len(page.Rows), len(page.Days))
		}
		for _, day := range page.Days {
			if days[day.Date] {
				t.Fatalf("%s 分在了两页里", day.Date)
			}
			days[day.Date] = true
			for _, r := range day.Rows {
				at, _ := time.Parse(time.RFC3339, r.At)
				if seen[r.ID] || at.In(tokyo).Format(time.DateOnly) != day.Date || len(r.Items) != 3 {
					t.Fatalf("%s 里的 %s（%s，%d 个组件）", day.Date, r.ID, r.At, len(r.Items))
				}
				seen[r.ID] = true
			}
		}
		if page.NextOffset == nil {
			break
		}
		in.Offset = *page.NextOffset
	}
	if len(seen) != releases || len(days) < 3 {
		t.Errorf("共 %d 次发布、%d 天", len(seen), len(days))
	}
}

func dayEvent(id, kind, detail string, minutesAgo int) database.ChangeEvent {
	return database.ChangeEvent{ID: id, Kind: kind, EntityKey: "shop/deployment/" + id, Source: "k8s", Origin: "manual", At: tq.Add(-time.Duration(minutesAgo) * time.Minute), Detail: detail}
}

// 平常事另放、写明各几条；作业没跑成、人调的副本数不算平常
func TestListChangeRows_ByDayPutsRoutineAside(t *testing.T) {
	f := &limitedChangeEvents{}
	f.rows = []database.ChangeEvent{
		dayEvent("hpa", "scale", `{"scaledBy":"hpa","replicas":{"from":2,"to":3}}`, 1),
		dayEvent("job-ok", "job_finished", `{"result":"succeeded"}`, 2),
		dayEvent("job-ok-2", "job_finished", `{"result":"succeeded"}`, 3),
		dayEvent("job-bad", "job_finished", `{"result":"failed"}`, 4),
		dayEvent("by-hand", "scale", `{"scaledBy":"manual","replicas":{"from":2,"to":3}}`, 5),
		dayEvent("started", "cronjob_started", `{"job":"x"}`, 6),
		dayEvent("config", "config_changed", `{}`, 7),
	}
	f.total = int64(len(f.rows))
	q := NewChangeQuery(f, &fakeCommands{}, &fakeUsers{})
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-2 * time.Hour), To: tq.Add(time.Hour), Limit: 50, Zone: time.UTC}
	names := func(rows []model.ChangeRow) string {
		out := ""
		for _, r := range rows {
			out += r.Items[0].Entity.Name + " "
		}
		return out
	}
	page, err := q.ListChangeRows(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	day := page.Days[0]
	if got := names(day.Rows); got != "job-bad by-hand config " {
		t.Errorf("要看的：%s", got)
	}
	if got := names(day.Routine); got != "hpa job-ok job-ok-2 started " {
		t.Errorf("平常事：%s", got)
	}
	if got := fmt.Sprint(day.Kinds); got != "[{job_finished 2} {scale 1} {cronjob_started 1}]" {
		t.Errorf("各几条：%s", got)
	}

	// 特意筛出来看的（种类、来源、一个对象）不收着
	for name, narrow := range map[string]func(*model.ChangeListQuery){
		"种类": func(q *model.ChangeListQuery) { q.Kinds = []string{"job_finished"} },
		"来源": func(q *model.ChangeListQuery) { q.Origins = []string{"manual"} },
		"对象": func(q *model.ChangeListQuery) { q.EntityKey = "shop/deployment/hpa" },
	} {
		only := in
		narrow(&only)
		page, err := q.ListChangeRows(context.Background(), only)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Days[0].Routine) != 0 || len(page.Days[0].Rows) == 0 {
			t.Errorf("筛%s：%d 条平常事、%d 行", name, len(page.Days[0].Routine), len(page.Days[0].Rows))
		}
	}
}

// 之后变差了、还没好的排在那一天的最前面，其余照时间；别的天不受影响
func TestChangeDays_WorseFirstWithinTheDay(t *testing.T) {
	row := func(id string, hoursAgo int, tone model.Tone) model.ChangeRow {
		r := model.ChangeRow{ID: id, At: tq.Add(-time.Duration(hoursAgo) * time.Hour).Format(time.RFC3339), Items: []model.ChangeItem{{ID: id, Kind: "rollout"}}}
		if tone != "" {
			r.After = &model.ReleaseAfter{Tone: tone}
		}
		return r
	}
	days := changeDays([]model.ChangeRow{row("a", 0, model.ToneOK), row("b", 1, ""), row("c", 2, model.ToneWarn), row("d", 30, model.ToneUnknown), row("e", 31, model.ToneWarn)}, time.UTC, true)
	got := []string{}
	for _, d := range days {
		for _, r := range d.Rows {
			got = append(got, r.ID)
		}
	}
	if len(days) != 2 || fmt.Sprint(got) != "[c a b e d]" {
		t.Errorf("%d 天：%v", len(days), got)
	}
}

// 平常事不列：往前取到够数为止，总数照样算上它们；全是平常事时一行都没有、总数不是 0
func TestListChangeRows_WithoutRoutine(t *testing.T) {
	f := &limitedChangeEvents{}
	for i := range 300 {
		f.rows = append(f.rows, dayEvent(fmt.Sprintf("job-%d", i), "job_finished", `{"result":"succeeded"}`, i+1))
	}
	f.rows = append(f.rows, dayEvent("by-hand", "scale", `{"scaledBy":"manual","replicas":{"from":2,"to":3}}`, 400), dayEvent("config", "config_changed", `{}`, 500))
	f.total = int64(len(f.rows))
	q := NewChangeQuery(f, &fakeCommands{}, &fakeUsers{})
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-24 * time.Hour), To: tq.Add(time.Hour), Limit: 1, WithoutRoutine: true}
	page, err := q.ListChangeRows(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 1 || page.Rows[0].Items[0].Entity.Name != "by-hand" || page.Total != 302 || page.NextOffset == nil {
		t.Fatalf("%d 行、共 %d 条、下一页 %v：%+v", len(page.Rows), page.Total, page.NextOffset, page.Rows)
	}
	in.Offset = *page.NextOffset
	if page, err = q.ListChangeRows(context.Background(), in); err != nil || len(page.Rows) != 1 || page.Rows[0].Items[0].Entity.Name != "config" || page.NextOffset != nil {
		t.Fatalf("第二页 %+v（%v）", page, err)
	}

	f.rows = f.rows[:300]
	f.total = 300
	in.Offset = 0
	if page, err = q.ListChangeRows(context.Background(), in); err != nil || len(page.Rows) != 0 || page.Total != 300 || page.NextOffset != nil {
		t.Errorf("全是平常事：%d 行、共 %d 条、下一页 %v（%v）", len(page.Rows), page.Total, page.NextOffset, err)
	}
}

// 要了按天分段、那段时间一条变更都没有：给的是空的 days，不是没有这一项 —— 页面靠它分得清「没有变更」与「主控没有给」。没要分段的没有这一项
func TestListChangeRows_ByDayWithNothing(t *testing.T) {
	q := NewChangeQuery(releaseEvents(0, 3), &fakeCommands{}, &fakeUsers{})
	in := model.ChangeListQuery{ClusterID: "c1", From: tq.Add(-time.Hour), To: tq, Limit: 7}
	for name, zone := range map[string]*time.Location{"按天分段": tokyo, "没要分段": nil} {
		in.Zone = zone
		page, err := q.ListChangeRows(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(string(raw), `"days":[]`); has != (zone != nil) || strings.Contains(string(raw), `"days"`) != (zone != nil) {
			t.Errorf("%s：%s", name, raw)
		}
	}
}
