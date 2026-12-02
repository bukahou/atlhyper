package changes

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

type latestRepo struct {
	fakeRepo
	latest map[string]time.Time
}

func (f *latestRepo) LatestByKind(context.Context, string, string) (map[string]time.Time, error) {
	return f.latest, nil
}

func rs(rev, image string, created time.Time) cluster.ReplicaSetBrief {
	return cluster.ReplicaSetBrief{Name: "api-" + rev, Namespace: "shop", Revision: rev, Image: image, CreatedAt: created}
}

// Master 启动后的第一份快照：按 ReplicaSet 补记库里还没有的发布（停机期间与 Master 自己的发布）；
// 已记过的、第一个版本（是创建不是发布）、超出保留期的不补
func TestOnSnapshot_BaselineBackfillsRollouts(t *testing.T) {
	now := t0
	d := deployment("api", "api:v4", 2)
	d.ReplicaSets = []cluster.ReplicaSetBrief{
		rs("1", "api:v1", now.Add(-40*24*time.Hour)), // 第一个版本：创建
		rs("2", "api:v2", now.Add(-31*24*time.Hour)), // 超出保留期
		rs("3", "api:v3", now.Add(-2*time.Hour)),     // 库里已记过（记录时刻晚于创建）
		rs("4", "api:v4", now.Add(-10*time.Minute)),  // 停机期间：要补
	}
	other := deployment("web", "web:v1", 1)
	other.ReplicaSets = []cluster.ReplicaSetBrief{rs("1", "web:v1", now.Add(-time.Hour))}
	repo := &latestRepo{latest: map[string]time.Time{"shop/deployment/api": now.Add(-2*time.Hour + 20*time.Second)}}
	r := NewChangeRecorder(&fakeSource{snap: &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{d, other}}}, repo)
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
	d.ReplicaSets = []cluster.ReplicaSetBrief{rs("1", "api:v1", now.Add(-time.Hour)), rs("2", "api:v2", now.Add(-time.Minute))}
	repo := &latestRepo{}
	src := &fakeSource{snap: &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{d}}}
	r := NewChangeRecorder(src, repo)
	r.now = func() time.Time { return now }
	r.OnSnapshot("c1")
	r.OnSnapshot("c1")
	if len(repo.events) != 1 {
		t.Errorf("第二份快照不该再补：%d 条", len(repo.events))
	}
}
