package k8s

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	resourcesquery "AtlHyper/atlhyper_master/api/query/resources"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// fixedSnapshot 快照固定为 snap
type fixedSnapshot struct{ snap *cluster.ClusterSnapshot }

func (f fixedSnapshot) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return f.snap, nil
}

type detailBody struct {
	Data       json.RawMessage `json:"data"`
	Code       string          `json:"code"`
	Collection *struct {
		State         string  `json:"state"`
		LastSuccessAt *string `json:"lastSuccessAt"`
		Reason        *string `json:"reason"`
	} `json:"collection"`
}

func callDetail(t *testing.T, h http.HandlerFunc, path string) (int, detailBody, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1&namespace=default&name=web", nil))
	var got detailBody
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s：%v %s", path, err, rec.Body)
	}
	return rec.Code, got, rec.Body.Bytes()
}

// 详情接口按这一类这一轮采没采到分开说：
// 采到且对象在 → 200 + collected；采到且对象不在 → 404 not_found（集群里没有了）；
// 沿用上次且对象在 → 200 + reused（是哪一次采到的）；没采到 / 沿用的里面也没有 → 404 not_collected + collection（不说成对象不在了）
func TestDetailHandler_Collection(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	last := fetched.Add(-90 * time.Second)
	found := func(context.Context, string, string, string) (*model.PodDetail, error) {
		return &model.PodDetail{Name: "web"}, nil
	}
	missing := func(context.Context, string, string, string) (*model.PodDetail, error) { return nil, nil }
	stale := func(unavailable bool) []cluster.StaleKind {
		return []cluster.StaleKind{{Kind: cluster.StaleKindPods, LastSuccessAt: last, Unavailable: unavailable}}
	}
	cases := []struct {
		name    string
		snap    cluster.ClusterSnapshot
		read    detailFunc[model.PodDetail]
		status  int
		code    string
		state   string
		lastAt  time.Time
		reason  string
		hasData bool
	}{
		{"采到、对象在（阳性对照）", cluster.ClusterSnapshot{FetchedAt: fetched}, found, http.StatusOK, "", "collected", fetched, "", true},
		{"采到、对象不在：仍是对象不在了（阳性对照）", cluster.ClusterSnapshot{FetchedAt: fetched}, missing, http.StatusNotFound, "not_found", "", time.Time{}, "", false},
		{"别的类没采到不影响这一类", cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindServices, Unavailable: true}}}, missing, http.StatusNotFound, "not_found", "", time.Time{}, "", false},
		{"沿用上次、对象在：照常给，标是哪一次采到的", cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: stale(false)}, found, http.StatusOK, "", "reused", last, "", true},
		{"沿用上次、里面没有这个对象：不说成对象不在了", cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: stale(false)}, missing, http.StatusNotFound, "not_collected", "reused", last, "", false},
		{"没采到、没有可沿用的", cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: stale(true)}, missing, http.StatusNotFound, "not_collected", "not_collected", last, "", false},
		{"Agent 太久没上报、对象不在", cluster.ClusterSnapshot{FetchedAt: fetched.Add(-10 * time.Minute)}, missing, http.StatusNotFound, "not_collected", "reused", fetched.Add(-10 * time.Minute), "agent_silent", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			snap := c.snap
			status, got, raw := callDetail(t, DetailHandler(fixedSnapshot{&snap}, true, cluster.StaleKindPods, c.read), "/api/v2/pods/detail")
			if status != c.status || got.Code != c.code {
				t.Fatalf("%d %s，要 %d %s：%s", status, got.Code, c.status, c.code, raw)
			}
			if c.hasData != (len(got.Data) > 0 && string(got.Data) != "null") {
				t.Errorf("data：%s", got.Data)
			}
			if c.state == "" {
				if got.Collection != nil {
					t.Errorf("对象不在了时不带 collection：%s", raw)
				}
				return
			}
			if got.Collection == nil || got.Collection.State != c.state {
				t.Fatalf("collection：%s", raw)
			}
			if got.Collection.LastSuccessAt == nil || *got.Collection.LastSuccessAt != c.lastAt.Format(time.RFC3339) {
				t.Errorf("lastSuccessAt：%s，要 %s", raw, c.lastAt.Format(time.RFC3339))
			}
			if (c.reason == "") != (got.Collection.Reason == nil) || (c.reason != "" && *got.Collection.Reason != c.reason) {
				t.Errorf("reason：%s", raw)
			}
		})
	}
}

// 没采到时的 404 与规格一致
func TestDetailHandler_NotCollectedMatchesSpec(t *testing.T) {
	snap := &cluster.ClusterSnapshot{FetchedAt: time.Now(), StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindPods, Unavailable: true}}}
	h := DetailHandler(fixedSnapshot{snap}, true, cluster.StaleKindPods, func(context.Context, string, string, string) (*model.PodDetail, error) { return nil, nil })
	status, _, raw := callDetail(t, h, "/api/v2/pods/detail")
	if status != http.StatusNotFound {
		t.Fatalf("%d %s", status, raw)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/pods/detail", http.StatusNotFound, raw)
}

// Agent 上报的快照里 Deployment 这一类这一轮的情况 → 存进仓库 → 详情接口（真的内存仓库 + 真的详情查询）
func TestDeploymentDetail_FromStoredSnapshot(t *testing.T) {
	store := memory.NewMemoryStore(time.Minute, time.Hour)
	snaps := resourcesquery.NewK8sQuery(store)
	details := resourcesquery.NewResourceDetailQuery(store, nil)
	h := DetailHandler(snaps, true, cluster.StaleKindDeployments, details.GetDeploymentDetail)
	now := time.Now().UTC().Truncate(time.Second)
	last := now.Add(-20 * time.Second)
	web := cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "default"}}
	steps := []struct {
		name   string
		snap   cluster.ClusterSnapshot
		status int
		code   string
		state  string
	}{
		{"沿用上一轮、里面有", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now, Deployments: []cluster.Deployment{web},
			StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, LastSuccessAt: last}}}, http.StatusOK, "", "reused"},
		{"沿用到上限后留空", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now,
			StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, LastSuccessAt: last, Unavailable: true}}}, http.StatusNotFound, "not_collected", "not_collected"},
		{"这一轮采到、没有这个对象", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now, Deployments: []cluster.Deployment{}}, http.StatusNotFound, "not_found", ""},
		{"这一轮采到、有这个对象", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now, Deployments: []cluster.Deployment{web}}, http.StatusOK, "", "collected"},
	}
	for _, s := range steps {
		snap := s.snap
		if err := store.SetSnapshot("c1", &snap); err != nil {
			t.Fatal(err)
		}
		status, got, raw := callDetail(t, h, "/api/v2/deployments/detail")
		state := ""
		if got.Collection != nil {
			state = got.Collection.State
		}
		if status != s.status || got.Code != s.code || state != s.state {
			t.Errorf("%s：%d %s %s；要 %d %s %s（%s）", s.name, status, got.Code, state, s.status, s.code, s.state, raw)
		}
	}
}
