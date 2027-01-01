package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 同一时刻一起出问题的一组：记下组、按组读回（按开立先后）；启动时读回近期开立的与没关闭的组员；
// 折叠视图只列代表（只看进行中时，代表也在进行中才折叠）
func TestIncidentCoGroup_RoundTripAndFold(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	for _, id := range []string{"inc-a", "inc-b", "inc-c", "inc-x"} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "incident", Severity: "high",
			Subject: "_cluster/host/" + id + ".example.com", StartedAt: at, CreatedAt: at, Source: database.IncidentSourceDetector,
			DetectorKey: "probe_unreachable", DetectorTarget: id + ".example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsIncident.SetCoGroup(ctx, "inc-a", []string{"inc-a", "inc-b", "inc-c"}); err != nil {
		t.Fatal(err)
	}
	group, err := db.AIOpsIncident.ListCoGroup(ctx, "inc-a")
	if err != nil || len(group) != 3 || group[0].ID != "inc-a" || group[2].CoGroupID != "inc-a" {
		t.Fatalf("按组读回：%v %+v", err, group)
	}
	if got := loadIncident(t, db, "inc-x").CoGroupID; got != "" {
		t.Errorf("不在组里的为空串：%q", got)
	}
	if empty, err := db.AIOpsIncident.ListCoGroup(ctx, ""); err != nil || len(empty) != 0 {
		t.Errorf("空的组编号什么也不读：%v %d", err, len(empty))
	}

	if err := db.AIOpsIncident.Resolve(ctx, "inc-b", at.Add(time.Hour), "recovered"); err != nil {
		t.Fatal(err)
	}
	restore, err := db.AIOpsIncident.ListForCoGroups(ctx, at.Add(30*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, inc := range restore {
		got[inc.ID] = true
	}
	if !got["inc-a"] || got["inc-b"] || !got["inc-c"] || got["inc-x"] {
		t.Errorf("没关闭的组员读回、关闭的与不在组里的（开立早于 since）不读：%v", got)
	}

	ids := func(opts database.AIOpsIncidentQueryOpts) []string {
		list, err := db.AIOpsIncident.List(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, inc := range list {
			out = append(out, inc.ID)
		}
		return out
	}
	if all := ids(database.AIOpsIncidentQueryOpts{ClusterID: "c1", ExcludeLinked: true, Limit: 10}); len(all) != 2 {
		t.Errorf("折叠视图只列代表与不在组里的：%v", all)
	}
	if err := db.AIOpsIncident.UpdateState(ctx, "inc-a", "recovery"); err != nil {
		t.Fatal(err)
	}
	if active := ids(database.AIOpsIncidentQueryOpts{ClusterID: "c1", ExcludeLinked: true, Phase: "active", Limit: 10}); len(active) != 2 {
		t.Errorf("只看进行中、代表已恢复：还在进行的组员单独列出：%v", active)
	}
	if flat := ids(database.AIOpsIncidentQueryOpts{ClusterID: "c1", Limit: 10}); len(flat) != 4 {
		t.Errorf("平铺：全部列出：%v", flat)
	}
}

// 代表后来按依赖归到了同一组里的另一起下面：两起不互相折叠掉，代表那一行还在
func TestIncidentCoGroup_RepresentativeLinkedInsideGroup(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	for _, id := range []string{"inc-a", "inc-b", "inc-c", "inc-root"} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "incident", Severity: "high", Subject: "shop/deployment/" + id, StartedAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsIncident.SetCoGroup(ctx, "inc-a", []string{"inc-a", "inc-b"}); err != nil {
		t.Fatal(err)
	}
	link := func(from, to string) {
		if err := db.AIOpsIncident.SaveLink(ctx, &database.AIOpsIncidentLink{IncidentID: from, ClusterID: "c1", RootIncidentID: to, Path: "[]", LinkedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	link("inc-a", "inc-b")    // 代表归到同一组里的 b 下面
	link("inc-c", "inc-root") // 别的照旧折叠
	for _, phase := range []string{"", "active"} {
		list, err := db.AIOpsIncident.List(ctx, database.AIOpsIncidentQueryOpts{ClusterID: "c1", ExcludeLinked: true, Phase: phase, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, inc := range list {
			got[inc.ID] = true
		}
		if len(got) != 2 || !got["inc-a"] || !got["inc-root"] {
			t.Errorf("阶段 %q 折叠之后列出 %v", phase, got)
		}
	}
}
