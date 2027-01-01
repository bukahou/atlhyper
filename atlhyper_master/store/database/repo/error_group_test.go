package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestErrorGroupRepo(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	r := db.ErrorGroups
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

	g := &database.ErrorGroup{ClusterID: "c1", Fingerprint: "fp1", Service: "checkout", Namespace: "shop", ErrorType: "", Operation: "POST /checkout", FirstSeen: t0, LastSeen: t0.Add(time.Minute)}
	if err := r.UpsertGroup(ctx, g); err != nil {
		t.Fatal(err)
	}
	// 再合入一段：第一次取早、最近一次取晚
	later := *g
	later.FirstSeen, later.LastSeen, later.Namespace = t0.Add(10*time.Minute), t0.Add(20*time.Minute), "shop2"
	if err := r.UpsertGroup(ctx, &later); err != nil {
		t.Fatal(err)
	}
	got, found, err := r.GetGroup(ctx, "c1", "fp1")
	if err != nil || !found {
		t.Fatalf("取一种：%v %v", found, err)
	}
	if !got.FirstSeen.Equal(t0) || !got.LastSeen.Equal(t0.Add(20*time.Minute)) || got.Namespace != "shop2" || got.ErrorType != "" {
		t.Errorf("合入后：%+v", got)
	}
	// 状态码与方法：这一段有的就记这一段的，没有的保留上一次的
	coded := later
	coded.StatusCode, coded.Method = 502, "GET"
	if err := r.UpsertGroup(ctx, &coded); err != nil {
		t.Fatal(err)
	}
	if err := r.UpsertGroup(ctx, &later); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := r.GetGroup(ctx, "c1", "fp1"); got.StatusCode != 502 || got.Method != "GET" {
		t.Errorf("没有状态码的一段不抹掉上一次的：%+v", got)
	}
	if _, found, err := r.GetGroup(ctx, "c1", "nope"); found || err != nil {
		t.Errorf("没有这一种：found=%v err=%v", found, err)
	}

	ok, err := r.SetKnown(ctx, "c1", "fp1", "alice", t0.Add(time.Hour))
	if err != nil || !ok {
		t.Fatalf("标为已知：%v %v", ok, err)
	}
	if ok, _ := r.SetKnown(ctx, "c1", "nope", "alice", t0); ok {
		t.Error("没有这一种时不算改了")
	}
	list, err := r.ListGroups(ctx, "c1", 10)
	if err != nil || len(list) != 1 || list[0].KnownBy != "alice" || list[0].KnownAt.IsZero() {
		t.Fatalf("列表：%+v %v", list, err)
	}

	// 回合：开一回、加次数、安静后结束
	if _, found, _ := r.OpenEpisode(ctx, "c1", "fp1"); found {
		t.Fatal("还没有回合")
	}
	if err := r.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: "fp1", StartedAt: t0, Count: 3, IncidentID: "inc-1"}); err != nil {
		t.Fatal(err)
	}
	if err := r.AddToEpisode(ctx, "c1", "fp1", t0, 4); err != nil {
		t.Fatal(err)
	}
	if err := r.AddToEpisode(ctx, "c1", "fp1", t0.Add(time.Second), 1); err == nil {
		t.Error("加到不存在的一回要报错")
	}
	open, found, err := r.OpenEpisode(ctx, "c1", "fp1")
	if err != nil || !found || open.Count != 7 || open.IncidentID != "inc-1" || !open.EndedAt.IsZero() {
		t.Fatalf("还没结束的一回：%+v %v %v", open, found, err)
	}
	if n, err := r.CloseQuietEpisodes(ctx, "c1", t0); err != nil || n != 0 {
		t.Errorf("最近一次晚于截止：不结束（%d %v）", n, err)
	}
	if n, err := r.CloseQuietEpisodes(ctx, "c1", t0.Add(24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("安静够久：结束 1 回（%d %v）", n, err)
	}
	eps, err := r.ListEpisodes(ctx, "c1", "fp1", 10)
	if err != nil || len(eps) != 1 || !eps[0].EndedAt.Equal(t0.Add(20*time.Minute)) {
		t.Fatalf("结束时间是最近一次：%+v %v", eps, err)
	}
	if err := r.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: "fp1", StartedAt: t0.Add(48 * time.Hour), Count: 1}); err != nil {
		t.Fatal(err)
	}
	sums, err := r.EpisodeSummaries(ctx, "c1")
	if err != nil || len(sums) != 1 || sums[0].Episodes != 2 || !sums[0].LatestOpen || !sums[0].LatestStartedAt.Equal(t0.Add(48*time.Hour)) || sums[0].LatestIncidentID != "" {
		t.Fatalf("回合概况：%+v %v", sums, err)
	}

	// 记着某起事件编号的有哪几种（那一回已经结束也算）；没记编号的回合不会被空编号查出来
	if fps, err := r.IncidentFingerprints(ctx, "c1", "inc-1"); err != nil || len(fps) != 1 || fps[0] != "fp1" {
		t.Errorf("记着 inc-1 的：%v %v", fps, err)
	}
	if fps, err := r.IncidentFingerprints(ctx, "c1", ""); err != nil || len(fps) != 0 {
		t.Errorf("空编号：%v %v", fps, err)
	}

	// 保留期：最近一次早于截止的种类连同各回删掉
	n, err := r.DeleteBefore(ctx, t0.Add(30*24*time.Hour))
	if err != nil || n != 3 {
		t.Fatalf("删除 1 种 + 2 回：%d %v", n, err)
	}
	if list, _ := r.ListGroups(ctx, "c1", 10); len(list) != 0 {
		t.Errorf("删完：%+v", list)
	}
}
