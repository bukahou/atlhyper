package changes

import (
	"context"
	"testing"
	"time"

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
