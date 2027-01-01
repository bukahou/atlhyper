package changes

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

func store(image, memory string) cluster.ContainerDetail {
	return cluster.ContainerDetail{Name: "store", Image: image, Limits: map[string]string{"memory": memory}}
}

// withSidecars 一个 Deployment 的快照；sidecars 为 nil = 旧版 Agent 不带这一项
func withSidecars(at time.Time, image string, sidecars []cluster.ContainerDetail) *cluster.ClusterSnapshot {
	d := deployment("api", image, 2)
	d.Template.Sidecars = sidecars
	return &cluster.ClusterSnapshot{FetchedAt: at, Deployments: []cluster.Deployment{d}}
}

// changesBetween 依次交两份快照，第二份比出来的变更
func changesBetween(t *testing.T, before, after *cluster.ClusterSnapshot) []map[string]any {
	t.Helper()
	src, repo := &fakeSource{snap: before}, &fakeRepo{}
	r := NewChangeRecorder(src, repo)
	r.now = func() time.Time { return t0 }
	r.OnSnapshot("c1")
	repo.events = nil
	src.snap = after
	r.OnSnapshot("c1")
	out := []map[string]any{}
	for _, e := range repo.events {
		if e.Kind != KindRollout || e.EntityKey != "shop/deployment/api" {
			t.Errorf("只该有这个对象的发布：%+v", e)
		}
		var d map[string]any
		if err := json.Unmarshal([]byte(e.Detail), &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

// 装新版 Station 的那一刻：上一份快照不带 sidecar 这一项，⛔ 不把「第一次看到」记成一次发布；倒过来（换回旧版）也不记
func TestSidecar_FirstReportedIsNotARollout(t *testing.T) {
	unknown, known := withSidecars(t0, "api:v1", nil), withSidecars(t0.Add(time.Minute), "api:v1", []cluster.ContainerDetail{store("store:v1", "4Gi")})
	if got := changesBetween(t, unknown, known); len(got) != 0 {
		t.Errorf("第一次报上来不算变更：%v", got)
	}
	if got := changesBetween(t, known, unknown); len(got) != 0 {
		t.Errorf("换回不带的旧版也不算：%v", got)
	}
	// 对照：同一刻主容器真的换了镜像，照记，里面不提 sidecar
	got := changesBetween(t, unknown, withSidecars(t0.Add(time.Minute), "api:v2", []cluster.ContainerDetail{store("store:v1", "4Gi")}))
	if len(got) != 1 || got[0]["sidecars"] != nil || got[0]["images"] == nil {
		t.Errorf("主容器的发布照记：%v", got)
	}
}

// sidecar 换镜像、改资源、改别的、加减一个，都是一次发布，写明改到的是哪个 sidecar
func TestSidecar_ChangesAreRollouts(t *testing.T) {
	base := []cluster.ContainerDetail{store("store:v1", "4Gi")}
	probed := store("store:v1", "4Gi")
	probed.ReadinessProbe = &cluster.Probe{}
	env := store("store:v1", "4Gi")
	env.Envs = []cluster.EnvVar{{Name: "MODE", Value: "a"}}
	for name, c := range map[string]struct {
		before, after []cluster.ContainerDetail
		image         string // 主容器换成的镜像
		want          map[string]any
	}{
		"换镜像": {base, []cluster.ContainerDetail{store("store:v2", "4Gi")}, "api:v1",
			map[string]any{"sidecars": []any{"store"}, "images": []any{map[string]any{"container": "store", "from": "store:v1", "to": "store:v2"}}}},
		"改资源":   {base, []cluster.ContainerDetail{store("store:v1", "8Gi")}, "api:v1", map[string]any{"sidecars": []any{"store"}, "resourcesChanged": true}},
		"改探针":   {base, []cluster.ContainerDetail{probed}, "api:v1", map[string]any{"sidecars": []any{"store"}, "parts": []any{PartProbes}}},
		"加环境变量": {base, []cluster.ContainerDetail{env}, "api:v1", map[string]any{"sidecars": []any{"store"}, "envCount": map[string]any{"from": 0.0, "to": 1.0}}},
		"加一个":   {[]cluster.ContainerDetail{}, base, "api:v1", map[string]any{"sidecars": []any{"store"}, "parts": []any{PartContainers}}},
		"减一个":   {base, []cluster.ContainerDetail{}, "api:v1", map[string]any{"sidecars": []any{"store"}, "parts": []any{PartContainers}}},
		"和主容器一起换": {base, []cluster.ContainerDetail{store("store:v2", "4Gi")}, "api:v2", map[string]any{"sidecars": []any{"store"},
			"images": []any{map[string]any{"container": "app", "from": "api:v1", "to": "api:v2"}, map[string]any{"container": "store", "from": "store:v1", "to": "store:v2"}}}},
		"没变": {base, base, "api:v1", nil},
	} {
		got := changesBetween(t, withSidecars(t0, "api:v1", c.before), withSidecars(t0.Add(time.Minute), c.image, c.after))
		if c.want == nil {
			if len(got) != 0 {
				t.Errorf("%s：%v", name, got)
			}
			continue
		}
		if len(got) != 1 {
			t.Errorf("%s：要正好一条发布，得到 %v", name, got)
			continue
		}
		if !reflect.DeepEqual(got[0], c.want) {
			t.Errorf("%s：%v\nwant %v", name, got[0], c.want)
		}
	}
}

// 主控停着时 sidecar 换过镜像：起来后按历史版本补记，写明是哪个 sidecar；旧版 Agent 不带的比不出来，照旧只补一条不带镜像的
func TestSidecar_BackfillNamesIt(t *testing.T) {
	for name, c := range map[string]struct {
		before, after map[string]string
		want          string
	}{
		"换过": {map[string]string{"store": "store:v1"}, map[string]string{"store": "store:v2"},
			`{"images":[{"container":"store","from":"store:v1","to":"store:v2"}],"sidecars":["store"]}`},
		"不带": {nil, map[string]string{"store": "store:v2"}, `{}`},
	} {
		old, cur := rs("1", "api:v1", t0.Add(-time.Hour)), rs("2", "api:v1", t0.Add(-time.Minute))
		old.SidecarImages, cur.SidecarImages = c.before, c.after
		snap := withSidecars(t0, "api:v1", []cluster.ContainerDetail{store("store:v2", "4Gi")})
		snap.ReplicaSets = []cluster.ReplicaSet{old, cur}
		repo := &latestRepo{}
		r := NewChangeRecorder(&fakeSource{snap: snap}, repo)
		r.now = func() time.Time { return t0 }
		r.OnSnapshot("c1")
		if len(repo.events) != 1 || repo.events[0].Detail != c.want {
			t.Errorf("%s：%+v", name, repo.events)
		}
	}
}

// 「发布到哪一版」只看主容器：只换了 sidecar 的不写成服务发了新版；一起换时版本取主容器的
func TestVersionOf_IgnoresSidecar(t *testing.T) {
	only := json.RawMessage(`{"images":[{"container":"store","from":"store:v7","to":"store:v8"}],"sidecars":["store"]}`)
	if v := VersionOf(only); v != nil {
		t.Errorf("只换了 sidecar：%+v", v)
	}
	both := json.RawMessage(`{"images":[{"container":"app","from":"api:v1","to":"api:v2"},{"container":"store","from":"store:v7","to":"store:v8"}],"sidecars":["store"]}`)
	if v := VersionOf(both); v == nil || *v != (model.ChangeVersion{From: "v1", To: "v2"}) {
		t.Errorf("一起换：%+v", v)
	}
	title, sub := Describe(model.ChangeItem{Kind: KindRollout, Detail: only})
	if text := title + strings.Join(sub, "；"); !strings.Contains(text, "store 的镜像从 store:v7 换成 store:v8") || !strings.Contains(text, "改到了 sidecar：store") {
		t.Errorf("写成话要说是 sidecar：%s %v", title, sub)
	}
}
