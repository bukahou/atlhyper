package changes

import (
	"context"
	"slices"
	"sort"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

type latestRepo struct {
	fakeRepo
	latest map[string]time.Time
}

func (f *latestRepo) LatestByKind(context.Context, string, string) (map[string]time.Time, error) {
	return f.latest, nil
}

func rs(rev, image string, created time.Time) cluster.ReplicaSet {
	return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Name: "api-" + rev, Namespace: "shop", OwnerKind: "Deployment", OwnerName: "api", CreatedAt: created}, Revision: rev, Image: image}
}

// Master 启动后的第一份快照：按 ReplicaSet 补记库里还没有的发布（停机期间与 Master 自己的发布）；
// 已记过的、第一个版本（是创建不是发布）、超出保留期的不补
func TestOnSnapshot_BaselineBackfillsRollouts(t *testing.T) {
	now := t0
	d := deployment("api", "api:v4", 2)
	sets := []cluster.ReplicaSet{
		rs("1", "api:v1", now.Add(-40*24*time.Hour)), // 第一个版本：创建
		rs("2", "api:v2", now.Add(-31*24*time.Hour)), // 超出保留期
		rs("3", "api:v3", now.Add(-2*time.Hour)),     // 库里已记过（记录时刻晚于创建）
		rs("4", "api:v4", now.Add(-10*time.Minute)),  // 停机期间：要补
	}
	other := deployment("web", "web:v1", 1)
	webRS := rs("1", "web:v1", now.Add(-time.Hour))
	webRS.OwnerName = "web"
	sets = append(sets, webRS)
	repo := &latestRepo{latest: map[string]time.Time{"shop/deployment/api": now.Add(-2*time.Hour + 20*time.Second)}}
	r := NewChangeRecorder(&fakeSource{snap: &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{d, other}, ReplicaSets: sets}}, repo)
	r.now = func() time.Time { return now }
	r.OnSnapshot("c1")

	if len(repo.events) != 1 {
		t.Fatalf("应只补 1 条：%+v", repo.events)
	}
	e := repo.events[0]
	if e.Kind != KindRollout || e.EntityKey != "shop/deployment/api" || !e.At.Equal(now.Add(-10*time.Minute)) || e.Source != SourceK8s {
		t.Errorf("补记的发布 %+v", e)
	}
	if e.Detail != `{"images":[{"container":"app","from":"api:v3","to":"api:v4"}]}` {
		t.Errorf("detail %s", e.Detail)
	}
}

// 补记只在第一份快照做一次；之后照常比对
func TestOnSnapshot_BackfillOnlyOnBaseline(t *testing.T) {
	now := t0
	d := deployment("api", "api:v2", 1)
	repo := &latestRepo{}
	src := &fakeSource{snap: &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{d}, ReplicaSets: []cluster.ReplicaSet{rs("1", "api:v1", now.Add(-time.Hour)), rs("2", "api:v2", now.Add(-time.Minute))}}}
	r := NewChangeRecorder(src, repo)
	r.now = func() time.Time { return now }
	r.OnSnapshot("c1")
	r.OnSnapshot("c1")
	if len(repo.events) != 1 {
		t.Errorf("第二份快照不该再补：%d 条", len(repo.events))
	}
}

// 旧版 Agent 不带版本号：按创建时间排，与 Deployment 同时创建的那个是第一个版本
func TestMissedRollouts_NoRevision(t *testing.T) {
	created := t0.Add(-5 * time.Hour)
	first := rs("", "", created.Add(2*time.Second))
	later := rs("", "", t0.Add(-time.Hour))
	got := missedRollouts([]cluster.ReplicaSet{later, first}, created, time.Time{}, t0.Add(-Keep))
	if len(got) != 1 || !got[0].at.Equal(t0.Add(-time.Hour)) {
		t.Errorf("%+v", got)
	}
}

// storeRepo 记下写进来的变更，按写进来的内容回答最近一条与列表（新主控读到的就是旧主控写下的）
type storeRepo struct{ fakeRepo }

func (f *storeRepo) LatestByKind(_ context.Context, _ string, kind string) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	for _, e := range f.events {
		if e.Kind == kind && e.At.After(out[e.EntityKey]) {
			out[e.EntityKey] = e.At
		}
	}
	return out, nil
}

func (f *storeRepo) List(_ context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	var out []database.ChangeEvent
	for _, e := range f.events {
		if (q.EntityKey == "" || e.EntityKey == q.EntityKey) && (len(q.Kinds) == 0 || slices.Contains(q.Kinds, e.Kind)) && !e.At.Before(q.Since) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// recreateSnapshot 一份快照：shop/api 的模板是 image，名下的 ReplicaSet 是 sets（Recreate：新版本的 ReplicaSet 等旧 Pod 停掉才建）
func recreateSnapshot(at time.Time, image string, sets ...cluster.ReplicaSet) *cluster.ClusterSnapshot {
	d := deployment("api", image, 1)
	d.Summary.CreatedAt = t0.Add(-48 * time.Hour)
	return &cluster.ClusterSnapshot{FetchedAt: at, Deployments: []cluster.Deployment{d}, ReplicaSets: sets}
}

func rolloutRows(events []database.ChangeEvent) []string {
	var out []string
	for _, e := range events {
		if e.Kind == KindRollout {
			out = append(out, e.At.Format(time.RFC3339)+" "+e.Detail)
		}
	}
	return out
}

// 主控自己的发布（Recreate）：旧主控看到模板变了记一条；新的 ReplicaSet 在旧 Pod 停掉后才建（晚于那一条），
// 新主控启动时按 ReplicaSet 补记，与库里最近一条前后值相同 —— 是同一次，不再记
func TestOnSnapshot_RecreateRestartRecordsOnce(t *testing.T) {
	v1 := rs("1", "api:v1", t0.Add(-48*time.Hour))
	changed := t0.Add(3 * time.Second)
	repo := &storeRepo{}

	old := NewChangeRecorder(&fakeSource{}, repo)
	old.now = func() time.Time { return changed }
	old.source = &fakeSource{snap: recreateSnapshot(t0, "api:v1", v1)}
	old.OnSnapshot("c1")
	old.source = &fakeSource{snap: recreateSnapshot(changed, "api:v2", v1)}
	old.OnSnapshot("c1")
	if got := rolloutRows(repo.events); len(got) != 1 {
		t.Fatalf("旧主控应记下这一次发布：%v", got)
	}

	v2 := rs("2", "api:v2", changed.Add(8*time.Second)) // 新主控 Pod 起来的时刻
	started := changed.Add(20 * time.Second)
	fresh := NewChangeRecorder(&fakeSource{snap: recreateSnapshot(started, "api:v2", v1, v2)}, repo)
	fresh.now = func() time.Time { return started }
	fresh.OnSnapshot("c1")

	want := []string{changed.Format(time.RFC3339) + ` {"images":[{"container":"app","from":"api:v1","to":"api:v2"}]}`}
	if got := rolloutRows(repo.events); !slices.Equal(got, want) {
		t.Errorf("重启前后同一次发布应只有一条\ngot  %q\nwant %q", got, want)
	}
}

// 对照：主控停着的时候又发了一次（前后值与库里最近一条不同），照常补记；与库里那一条相同的那一次不补
func TestOnSnapshot_RecreateRestartKeepsAnotherRelease(t *testing.T) {
	v1 := rs("1", "api:v1", t0.Add(-48*time.Hour))
	changed := t0.Add(3 * time.Second)
	repo := &storeRepo{}
	old := NewChangeRecorder(&fakeSource{snap: recreateSnapshot(t0, "api:v1", v1)}, repo)
	old.now = func() time.Time { return changed }
	old.OnSnapshot("c1")
	old.source = &fakeSource{snap: recreateSnapshot(changed, "api:v2", v1)}
	old.OnSnapshot("c1")

	v2 := rs("2", "api:v2", changed.Add(8*time.Second))
	v3 := rs("3", "api:v3", changed.Add(40*time.Second)) // 停着的时候又发了一次
	started := changed.Add(60 * time.Second)
	fresh := NewChangeRecorder(&fakeSource{snap: recreateSnapshot(started, "api:v3", v1, v2, v3)}, repo)
	fresh.now = func() time.Time { return started }
	fresh.OnSnapshot("c1")

	want := []string{
		changed.Format(time.RFC3339) + ` {"images":[{"container":"app","from":"api:v1","to":"api:v2"}]}`,
		v3.CreatedAt.Format(time.RFC3339) + ` {"images":[{"container":"app","from":"api:v2","to":"api:v3"}]}`,
	}
	if got := rolloutRows(repo.events); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// 同一次的认法：镜像前后值都相同才算；镜像没变的那次（只改了环境变量等）比不出前后值，照常补记
func TestSameAsRecorded(t *testing.T) {
	rec := []imageChange{{Container: "app", From: "api:v1", To: "api:v2"}}
	cases := map[string]struct {
		c         missedRollout
		container string
		want      bool
	}{
		"前后值相同":        {missedRollout{from: "api:v1", to: "api:v2"}, "app", true},
		"默认仓库写法不同也算相同": {missedRollout{from: "docker.io/api:v1", to: "api:v2"}, "app", true},
		"目标不同":         {missedRollout{from: "api:v2", to: "api:v3"}, "app", false},
		"来处不同":         {missedRollout{from: "api:v0", to: "api:v2"}, "app", false},
		"别的容器":         {missedRollout{from: "api:v1", to: "api:v2"}, "sidecar", false},
		"镜像没变（比不出前后值）": {missedRollout{from: "api:v2", to: "api:v2"}, "app", false},
		"上一版本的镜像不知道":   {missedRollout{from: "", to: "api:v2"}, "app", false},
	}
	for name, tc := range cases {
		if got := sameAsRecorded(tc.c, tc.container, rec); got != tc.want {
			t.Errorf("%s：got %v want %v", name, got, tc.want)
		}
	}
	// 主容器没换、只换了 sidecar：看 sidecar 的那一条记过没有
	store := []imageChange{{Container: "store", From: "store:v1", To: "store:v2"}}
	only := missedRollout{from: "api:v2", to: "api:v2", sidecars: store}
	if !sameAsRecorded(only, "app", store) || sameAsRecorded(only, "app", rec) {
		t.Error("只换了 sidecar 的按 sidecar 的前后值认")
	}
	if sameAsRecorded(missedRollout{from: "api:v1", to: "api:v2"}, "app", nil) {
		t.Error("库里没有记录时不算同一次")
	}
}
