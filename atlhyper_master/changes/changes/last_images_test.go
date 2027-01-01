package changes

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/cluster"
)

// station 一个 StatefulSet（主容器 app、sidecar store）与一个 DaemonSet（agent），连同它们名下的 Pod
type station struct {
	app, store, agent string
	created, started  time.Time // 对象、Pod 什么时候建的
	stale             bool      // 这一轮没采到这两类
	noAgent           bool      // DaemonSet 删了
}

func (s station) at(at time.Time) *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{FetchedAt: at}
	if s.stale {
		snap.StaleKinds = []cluster.StaleKind{{Kind: staleStatefulSets}, {Kind: staleDaemonSets}}
		return snap
	}
	pod := func(kind, name string, c cluster.ContainerDetail) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "watch", Name: name + "-0", OwnerKind: kind, OwnerName: name, CreatedAt: s.started}, Containers: []cluster.PodContainerDetail{{Name: c.Name, Image: c.Image}}}
	}
	app, store, agent := cluster.ContainerDetail{Name: "app", Image: s.app}, cluster.ContainerDetail{Name: "store", Image: s.store}, cluster.ContainerDetail{Name: "agent", Image: s.agent}
	snap.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "watch", Name: "station", CreatedAt: s.created}, Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{app}, Sidecars: []cluster.ContainerDetail{store}}}}
	snap.Pods = []cluster.Pod{pod("StatefulSet", "station", app)}
	if !s.noAgent {
		snap.DaemonSets = []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "watch", Name: "agent", CreatedAt: s.created}, Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{agent}}}}
		snap.Pods = append(snap.Pods, pod("DaemonSet", "agent", agent))
	}
	return snap
}

// masters 几个主控先后用同一个库：每一段是一个主控收到的几份快照；返回每一段记下的发布
func masters(t *testing.T, runs ...[]*cluster.ClusterSnapshot) [][]string {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	var out [][]string
	told := map[string]bool{}
	for _, snaps := range runs {
		src := &fakeSource{}
		r := NewChangeRecorder(src, db.ChangeEvents).WithWorkloadImages(db.WorkloadImages)
		for _, snap := range snaps {
			src.snap = snap
			r.now = func() time.Time { return snap.FetchedAt }
			r.OnSnapshot("c1")
		}
		events, err := db.ChangeEvents.List(context.Background(), database.ChangeEventQuery{ClusterID: "c1", Kinds: []string{KindRollout}, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		added := []string{}
		for _, e := range events {
			if !told[e.ID] {
				told[e.ID] = true
				added = append(added, fmt.Sprintf("%s %s %s", e.EntityKey, e.At.Sub(t0).Round(time.Second), e.Detail))
			}
		}
		slices.Sort(added)
		out = append(out, added)
	}
	return out
}

func wantRuns(t *testing.T, got [][]string, want ...[]string) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(a, b []string) bool { return slices.Equal(a, b) }) {
		t.Errorf("各次主控记下的发布：\n%q\n要\n%q", got, want)
	}
}

// StatefulSet、DaemonSet 在主控停着的时候换了镜像：新主控的第一份快照补记一次，时刻是新 Pod 建的时候；之后再重启几次都不再记
func TestLastImages_UpdateWhileDown(t *testing.T) {
	v1 := station{app: "station:v1", store: "store:24", agent: "agent:v1", created: t0.Add(-240 * time.Hour), started: t0.Add(-200 * time.Hour)}
	v2 := v1
	v2.app, v2.agent, v2.started = "station:v2", "agent:v2", t0.Add(10*time.Minute)
	wantRuns(t, masters(t,
		[]*cluster.ClusterSnapshot{v1.at(t0), v1.at(t0.Add(time.Minute))},
		[]*cluster.ClusterSnapshot{v2.at(t0.Add(12 * time.Minute)), v2.at(t0.Add(13 * time.Minute))},
		[]*cluster.ClusterSnapshot{v2.at(t0.Add(time.Hour))},
		[]*cluster.ClusterSnapshot{v2.at(t0.Add(2 * time.Hour))},
	), []string{}, []string{
		`watch/daemonset/agent 10m0s {"images":[{"container":"agent","from":"agent:v1","to":"agent:v2"}]}`,
		`watch/statefulset/station 10m0s {"images":[{"container":"app","from":"station:v1","to":"station:v2"}]}`,
	}, []string{}, []string{})
}

// 主控停下之前已经看到、记过的，新主控不再记；sidecar 换了镜像也补得出，写明是哪一个
func TestLastImages_RecordedOnceBeforeStop(t *testing.T) {
	v1 := station{app: "station:v1", store: "store:24", agent: "agent:v1", created: t0.Add(-240 * time.Hour), started: t0.Add(-200 * time.Hour)}
	v2, v3 := v1, v1
	v2.app = "station:v2"
	v3.app, v3.store = "station:v2", "store:25"
	wantRuns(t, masters(t,
		[]*cluster.ClusterSnapshot{v1.at(t0), v2.at(t0.Add(time.Minute))},
		[]*cluster.ClusterSnapshot{v2.at(t0.Add(3 * time.Minute))},
		[]*cluster.ClusterSnapshot{v3.at(t0.Add(time.Hour))},
	), []string{`watch/statefulset/station 1m0s {"images":[{"container":"app","from":"station:v1","to":"station:v2"}]}`}, []string{},
		[]string{`watch/statefulset/station 1h0m0s {"images":[{"container":"store","from":"store:24","to":"store:25"}],"sidecars":["store"]}`})
}

// 第一次装上、这一轮没采到、删掉之后重建的、镜像只是写法不同的，都不是更新
func TestLastImages_NotAnUpdate(t *testing.T) {
	v1 := station{app: "station:v1", store: "store:24", agent: "agent", created: t0.Add(-240 * time.Hour), started: t0.Add(-200 * time.Hour)}
	missed, rebuilt, spelled, without := v1, v1, v1, v1
	missed.stale = true
	rebuilt.app, rebuilt.agent, rebuilt.created = "station:v9", "agent:v9", t0.Add(30*time.Minute)
	spelled.agent = "docker.io/library/agent:latest"
	without.noAgent = true
	wantRuns(t, masters(t,
		[]*cluster.ClusterSnapshot{v1.at(t0)},
		[]*cluster.ClusterSnapshot{missed.at(t0.Add(time.Minute)), v1.at(t0.Add(2 * time.Minute))},
		[]*cluster.ClusterSnapshot{spelled.at(t0.Add(3 * time.Minute))},
		[]*cluster.ClusterSnapshot{without.at(t0.Add(4 * time.Minute))},
		[]*cluster.ClusterSnapshot{rebuilt.at(t0.Add(time.Hour))},
	), []string{}, []string{}, []string{}, []string{}, []string{})
}
