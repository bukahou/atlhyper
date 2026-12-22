package changes

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

const (
	imgApp   = "registry.example.com/shop/checkout:1.4"
	imgNew   = "registry.example.com/shop/checkout:1.5"
	imgPause = "registry.example.com/pause:3.10"
	imgProxy = "registry.example.com/mesh/proxy:2.0"
	podKey   = "shop/pod/checkout-7d9f-abc"
)

var podBorn = t0.Add(-time.Hour)

// historyRepo 库里已有的就地改动记录（List 按时间倒序返回）
type historyRepo struct {
	fakeRepo
	history []database.ChangeEvent
	listErr error
}

func (h *historyRepo) List(context.Context, database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	return h.history, h.listErr
}

func driftPod(name, rs, app string, born time.Time) cluster.Pod {
	return cluster.Pod{
		Summary: cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: rs, CreatedAt: born},
		// 第二个是注入的旁路容器：模板里没有
		Containers: []cluster.PodContainerDetail{{Name: "app", Image: app}, {Name: "mesh-proxy", Image: imgProxy}},
	}
}

func driftRS(name, rev, image string) cluster.ReplicaSet {
	return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: name, OwnerKind: "Deployment", OwnerName: "checkout"}, Revision: rev, Image: image}
}

// driftSnap 一个 Deployment（模板 tpl，不在滚动更新中）、它当前版本的 ReplicaSet，与给定的 Pod
func driftSnap(tpl string, pods ...cluster.Pod) *cluster.ClusterSnapshot {
	d := deployment("checkout", tpl, 1)
	d.Summary.Updated = 1
	return &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{d}, ReplicaSets: []cluster.ReplicaSet{driftRS("checkout-7d9f", "3", tpl)}, Pods: pods}
}

func stale(s *cluster.ClusterSnapshot, kinds ...string) *cluster.ClusterSnapshot {
	for _, k := range kinds {
		s.StaleKinds = append(s.StaleKinds, cluster.StaleKind{Kind: k})
	}
	return s
}

// feedPods 依次喂快照，返回每一轮记下的 Pod 镜像改动（其余种类不看）
func feedPods(t *testing.T, repo *historyRepo, snaps ...*cluster.ClusterSnapshot) [][]map[string]any {
	t.Helper()
	src := &fakeSource{}
	r := NewChangeRecorder(src, repo)
	r.now = func() time.Time { return t0 }
	n := 0
	r.newID = func() string { n++; return fmt.Sprintf("id-%d", n) }
	var rounds [][]map[string]any
	for i, s := range snaps {
		s.FetchedAt = t0.Add(time.Duration(i) * 10 * time.Second)
		src.snap = s
		before := len(repo.events)
		r.OnSnapshot("c1")
		round := []map[string]any{}
		for _, e := range repo.events[before:] {
			if e.Kind != KindPodImageChanged {
				continue
			}
			d := map[string]any{}
			if err := json.Unmarshal([]byte(e.Detail), &d); err != nil {
				t.Fatalf("详情：%v", err)
			}
			d["_entity"], d["_origin"] = e.EntityKey, e.Origin
			round = append(round, d)
		}
		rounds = append(rounds, round)
	}
	return rounds
}

func wantDrift(t *testing.T, label string, got []map[string]any, want ...map[string]any) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s：条数 %d，想要 %d：%v", label, len(got), len(want), got)
	}
	for i := range want {
		for k, v := range want[i] {
			if got[i][k] != v {
				t.Errorf("%s 第 %d 条 %s = %v，想要 %v（%v）", label, i, k, got[i][k], v, got[i])
			}
		}
	}
}

// 同一个 Pod 的镜像被就地换掉：记一条（带模板写的），之后几轮镜像不变不再记
func TestImageDrift_InPlaceChangeRecorded(t *testing.T) {
	rounds := feedPods(t, &historyRepo{},
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
	)
	wantDrift(t, "基线", rounds[0])
	wantDrift(t, "就地换掉", rounds[1], map[string]any{"_entity": podKey, "_origin": OriginUnknown, "container": "app", "from": imgApp, "to": imgPause, "template": imgApp, "restored": false})
	wantDrift(t, "之后几轮不再记", append(rounds[2], rounds[3]...))
}

// 换回来再记一条（restored）
func TestImageDrift_RestoreRecorded(t *testing.T) {
	rounds := feedPods(t, &historyRepo{},
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)),
	)
	wantDrift(t, "换掉", rounds[1], map[string]any{"from": imgApp, "to": imgPause, "restored": false})
	wantDrift(t, "换回来", rounds[2], map[string]any{"container": "app", "from": imgPause, "to": imgApp, "template": imgApp, "restored": true})
}

// 主控刚启动、第一份快照里 Pod 已与模板不一致：记一条（from 为空）；库里已有这个 Pod 的同样记录时不再记
func TestImageDrift_TemplateMismatchOnFirstSnapshot(t *testing.T) {
	snap := func() *cluster.ClusterSnapshot {
		return driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn))
	}
	rounds := feedPods(t, &historyRepo{}, snap(), snap())
	wantDrift(t, "第一份", rounds[0], map[string]any{"_entity": podKey, "container": "app", "from": "", "to": imgPause, "template": imgApp, "restored": false})
	wantDrift(t, "下一轮不再记", rounds[1])

	recorded := func(at time.Time, to string) *historyRepo {
		return &historyRepo{history: []database.ChangeEvent{{ID: "old", ClusterID: "c1", At: at, Kind: KindPodImageChanged, EntityKey: podKey,
			Detail: `{"container":"app","from":"` + imgApp + `","to":"` + to + `","template":"` + imgApp + `","restored":false}`}}}
	}
	// 重启前已经记过「换成 pause」：同一个 Pod（记录晚于它创建），不再记
	wantDrift(t, "已记过", feedPods(t, recorded(podBorn.Add(10*time.Minute), imgPause), snap())[0])
	// 重启前记过「换成 pause」，停机期间又换回来：记一条换回来
	back := driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn))
	wantDrift(t, "停机期间换回来", feedPods(t, recorded(podBorn.Add(10*time.Minute), imgPause), back)[0],
		map[string]any{"from": imgPause, "to": imgApp, "restored": true})
	// 记录早于这个 Pod 创建（是同名的上一个 Pod）：按模板比
	wantDrift(t, "上一个同名 Pod 的记录不算", feedPods(t, recorded(podBorn.Add(-time.Minute), imgPause), snap())[0],
		map[string]any{"from": "", "to": imgPause})
	// 读库失败：这一轮不比（免得重复记）
	wantDrift(t, "读库失败", feedPods(t, &historyRepo{listErr: fmt.Errorf("db busy")}, snap())[0])
}

// 对照：滚动发布建的新 Pod、同名重建的 Pod 都不是就地改动
func TestImageDrift_NewPodsAreNotInPlace(t *testing.T) {
	rollout := driftSnap(imgNew, driftPod("checkout-8e0a-def", "checkout-8e0a", imgNew, t0))
	rollout.ReplicaSets = []cluster.ReplicaSet{driftRS("checkout-7d9f", "3", imgApp), driftRS("checkout-8e0a", "4", imgNew)}
	rounds := feedPods(t, &historyRepo{}, driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)), rollout)
	wantDrift(t, "滚动发布", rounds[1])

	sts := func(image string, born time.Time) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{
			StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "db", Namespace: "shop", Replicas: 1, Updated: 1},
				Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: image}}}}},
			Pods: []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-0", Namespace: "shop", OwnerKind: "StatefulSet", OwnerName: "db", CreatedAt: born},
				Containers: []cluster.PodContainerDetail{{Name: "app", Image: image}}}},
		}
	}
	rounds = feedPods(t, &historyRepo{}, sts(imgApp, podBorn), sts(imgNew, t0))
	wantDrift(t, "同名重建（创建时刻不同）", rounds[1])
}

// 对照：注入的旁路容器模板里没有，不比模板
func TestImageDrift_SidecarNotComparedWithTemplate(t *testing.T) {
	rounds := feedPods(t, &historyRepo{}, driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)))
	wantDrift(t, "旁路容器", rounds[0])
}

// 对照：Pod 这一类这一轮没采到时不记，也不记「换回来」；之后采到时只和上一次采到的比
func TestImageDrift_PodsNotCollectedThisRound(t *testing.T) {
	rounds := feedPods(t, &historyRepo{},
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
		stale(driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgApp, podBorn)), cluster.StaleKindPods),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
	)
	wantDrift(t, "换掉", rounds[1], map[string]any{"to": imgPause})
	wantDrift(t, "没采到的一轮", rounds[2])
	wantDrift(t, "再采到、镜像没变", rounds[3])

	// 第一份就没采到 Pod：那一份不比；第一次采到的那份按模板比
	rounds = feedPods(t, &historyRepo{},
		stale(driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)), cluster.StaleKindPods),
		driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)),
	)
	wantDrift(t, "基线没采到", rounds[0])
	wantDrift(t, "第一次采到", rounds[1], map[string]any{"from": "", "to": imgPause})
}

// 对照：滚动更新中、属主这一轮没采到、Pod 不属于当前版本时不比模板
func TestImageDrift_TemplateNotComparable(t *testing.T) {
	updating := driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn))
	updating.Deployments[0].Summary.Updated = 0
	wantDrift(t, "滚动更新中", feedPods(t, &historyRepo{}, updating)[0])

	wantDrift(t, "Deployment 没采到", feedPods(t, &historyRepo{}, stale(driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)), cluster.StaleKindDeployments))[0])
	wantDrift(t, "ReplicaSet 没采到", feedPods(t, &historyRepo{}, stale(driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn)), cluster.StaleKindReplicaSets))[0])

	old := driftSnap(imgApp, driftPod("checkout-7d9f-abc", "checkout-7d9f", imgPause, podBorn))
	old.ReplicaSets = append(old.ReplicaSets, driftRS("checkout-8e0a", "4", imgApp))
	wantDrift(t, "不是当前版本", feedPods(t, &historyRepo{}, old)[0])
}

func TestSameImage(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"nginx:1.27", "docker.io/library/nginx:1.27", true},
		{"registry.example.com/app:1.4", "registry.example.com/app:1.4@sha256:abc", true},
		{"registry.example.com/app:1.4@sha256:abc", "registry.example.com/app:1.4@sha256:def", false},
		{"registry.example.com/app:1.4", "registry.example.com/app:1.5", false},
	} {
		if got := SameImage(c.a, c.b); got != c.same {
			t.Errorf("SameImage(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// Agent 报的是运行中的镜像（容器状态里的；容器还没起来时是 spec 里写的）：钉了摘要的镜像跑起来后报成镜像 ID（sha256:…），
// 与模板的写法不同，不能当成不一致；同一个 Pod 从「还没起来」到「跑起来」写法变了，也不是就地改动
func TestImageDrift_RunningImageIDNotADrift(t *testing.T) {
	const pinned = "registry.example.com/net/agent:v1.2@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	const runningID = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	snap := func(image string) *cluster.ClusterSnapshot {
		return driftSnap(pinned, driftPod("checkout-7d9f-abc", "checkout-7d9f", image, podBorn))
	}
	rounds := feedPods(t, &historyRepo{}, snap(runningID), snap(pinned), snap(runningID))
	wantDrift(t, "跑起来报镜像 ID：不比模板", rounds[0])
	wantDrift(t, "写法在 spec 与镜像 ID 之间变：不是就地改动", append(rounds[1], rounds[2]...))
	// 镜像 ID 变了（两边都是 ID）：照记
	rounds = feedPods(t, &historyRepo{}, snap(runningID), snap("sha256:3333333333333333333333333333333333333333333333333333333333333333"))
	wantDrift(t, "镜像 ID 变了", rounds[1], map[string]any{"from": runningID})
	// 运行时补全了默认仓库与标签：不是就地改动、也不算与模板不一致
	short := driftSnap("nginx", driftPod("checkout-7d9f-abc", "checkout-7d9f", "nginx", podBorn))
	full := driftSnap("nginx", driftPod("checkout-7d9f-abc", "checkout-7d9f", "docker.io/library/nginx:latest", podBorn))
	rounds = feedPods(t, &historyRepo{}, full, short, full)
	wantDrift(t, "补全的写法", append(append(rounds[0], rounds[1]...), rounds[2]...))
	// 容器状态里暂时没有镜像（空串）：不比
	rounds = feedPods(t, &historyRepo{}, snap(pinned), snap(""), snap(pinned))
	wantDrift(t, "空串", append(append(rounds[0], rounds[1]...), rounds[2]...))
}
