package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakePreview struct {
	out *model.OpsPreview
	err error
	got []string
	req model.OpsPreviewRequest
}

func (f *fakePreview) GetOpsPreview(_ context.Context, clusterID string, req model.OpsPreviewRequest) (*model.OpsPreview, error) {
	f.got = []string{clusterID, req.Kind, req.Action, req.Namespace, req.Name}
	f.req = req
	return f.out, f.err
}

func TestOpsPreview_Responses(t *testing.T) {
	ok := &model.OpsPreview{Kind: "pod", Action: "restart",
		Facts:      []model.Phrase{model.NewPhrase(model.PreviewOwner, map[string]any{"kind": "deployment", "name": "checkout"})},
		Warnings:   []model.Phrase{model.NewPhrase(model.PreviewOnlyInstance, map[string]any{"kind": "deployment", "name": "checkout"})},
		Containers: []model.PreviewContainer{{Name: "app", Image: "app:v1"}},
		Argo: &model.PlanArgo{App: "argocd/shop", PolicyKnown: true, AutoSync: true, Blocked: true,
			GitEdits: []model.PlanGitEdit{{Field: "spec.replicas", Value: "3"}}, RepoURL: "https://git.example.com/infra.git", Path: "apps/shop"},
		Impact: &model.PlanImpact{Add: 1, PodCPUMilli: 500, PodMemoryBytes: 1 << 30, Need: 1, Fits: model.FitsNo,
			Room:     []model.PlanNodeRoom{{Node: "n1", CPUFreeMilli: 200, MemoryFreeBytes: 1 << 29, Fits: 0}},
			Short:    []string{"n1"},
			Warnings: []model.Phrase{model.NewPhrase(model.PlanLimitBelowRequest, map[string]any{"key": "memory", "request": "2Gi", "limit": "1Gi"})}}}
	for name, c := range map[string]struct {
		query string
		f     *fakePreview
		code  int
	}{
		"成功":       {"cluster_id=c1&kind=pod&action=restart&namespace=shop&name=p", &fakePreview{out: ok}, http.StatusOK},
		"节点不带命名空间": {"cluster_id=c1&kind=node&action=cordon&name=n1", &fakePreview{out: ok}, http.StatusOK},
		"缺命名空间":    {"cluster_id=c1&kind=pod&action=restart&name=p", &fakePreview{out: ok}, http.StatusBadRequest},
		"不在允许名单":   {"cluster_id=c1&kind=pod&action=scale&namespace=a&name=p", &fakePreview{err: model.ErrPreviewNotAllowed}, http.StatusBadRequest},
		"找不到对象":    {"cluster_id=c1&kind=pod&action=restart&namespace=a&name=p", &fakePreview{err: model.ErrPreviewTargetNotFound}, http.StatusNotFound},
		"还没有快照":    {"cluster_id=c1&kind=pod&action=restart&namespace=a&name=p", &fakePreview{}, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewOpsPreviewHandler(c.f).Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/ops/preview?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if name == "成功" {
			if c.f.got[1] != "pod" || c.f.got[2] != "restart" || c.f.got[3] != "shop" {
				t.Errorf("参数 %v", c.f.got)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/ops/preview", http.StatusOK, rec.Body.Bytes())
		}
	}
}

// 调副本数时带上弹窗里填的数：按与下发同一套范围校验，交给预览；别的动作不接受
func TestOpsPreview_ReplicasParam(t *testing.T) {
	base := "cluster_id=c1&kind=deployment&namespace=shop&name=web"
	for name, c := range map[string]struct {
		query string
		code  int
		want  *int32
	}{
		"填了副本数":   {base + "&action=scale&replicas=4", http.StatusOK, ptrInt32(4)},
		"还没填":     {base + "&action=scale", http.StatusOK, nil},
		"不是数字":    {base + "&action=scale&replicas=abc", http.StatusBadRequest, nil},
		"负数":      {base + "&action=scale&replicas=-1", http.StatusBadRequest, nil},
		"超过上限":    {base + "&action=scale&replicas=100000", http.StatusBadRequest, nil},
		"别的动作不接受": {base + "&action=restart&replicas=2", http.StatusBadRequest, nil},
	} {
		f := &fakePreview{out: &model.OpsPreview{Kind: "deployment", Action: "scale", Facts: []model.Phrase{}, Warnings: []model.Phrase{}, Containers: []model.PreviewContainer{}}}
		rec := httptest.NewRecorder()
		NewOpsPreviewHandler(f).Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/ops/preview?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
			continue
		}
		if c.code == http.StatusOK && ((f.req.Replicas == nil) != (c.want == nil) || (c.want != nil && *f.req.Replicas != *c.want)) {
			t.Errorf("%s：交给预览的副本数 %v", name, f.req.Replicas)
		}
	}
}

func ptrInt32(n int32) *int32 { return &n }
