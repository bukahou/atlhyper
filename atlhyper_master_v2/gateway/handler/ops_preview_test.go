package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakePreview struct {
	out *model.OpsPreview
	err error
	got []string
}

func (f *fakePreview) GetOpsPreview(_ context.Context, clusterID, kind, action, namespace, name string) (*model.OpsPreview, error) {
	f.got = []string{clusterID, kind, action, namespace, name}
	return f.out, f.err
}

func TestOpsPreview_Responses(t *testing.T) {
	ok := &model.OpsPreview{Kind: "pod", Action: "restart",
		Facts:      []model.Phrase{model.NewPhrase(model.PreviewOwner, map[string]any{"kind": "deployment", "name": "checkout"})},
		Warnings:   []model.Phrase{model.NewPhrase(model.PreviewOnlyInstance, map[string]any{"kind": "deployment", "name": "checkout"})},
		Containers: []model.PreviewContainer{{Name: "app", Image: "app:v1"}}}
	for name, c := range map[string]struct {
		query string
		f     *fakePreview
		code  int
	}{
		"成功":             {"cluster_id=c1&kind=pod&action=restart&namespace=shop&name=p", &fakePreview{out: ok}, http.StatusOK},
		"节点不带命名空间":       {"cluster_id=c1&kind=node&action=cordon&name=n1", &fakePreview{out: ok}, http.StatusOK},
		"缺命名空间":          {"cluster_id=c1&kind=pod&action=restart&name=p", &fakePreview{out: ok}, http.StatusBadRequest},
		"不在允许名单":         {"cluster_id=c1&kind=pod&action=scale&namespace=a&name=p", &fakePreview{err: model.ErrPreviewNotAllowed}, http.StatusBadRequest},
		"找不到对象":          {"cluster_id=c1&kind=pod&action=restart&namespace=a&name=p", &fakePreview{err: model.ErrPreviewTargetNotFound}, http.StatusNotFound},
		"还没有快照":          {"cluster_id=c1&kind=pod&action=restart&namespace=a&name=p", &fakePreview{}, http.StatusNotFound},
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
