package settings

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 能拿到快照的存储（service.Query 满足）
type snapRepoServiceStore struct {
	fakeRepoServiceStore
	snap *cluster.ClusterSnapshot
}

func (s *snapRepoServiceStore) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

// 登记服务时的选项由后端给：同名服务两个环境的带环境选项（有名字的在前、未标环境最后），只有一个环境的为空数组（页面不出现环境选择）
func TestGitHubServiceOptions(t *testing.T) {
	store := &snapRepoServiceStore{snap: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "prod"},
		{Namespace: "shop", Name: "checkout", Environment: ""},
		{Namespace: "shop", Name: "gateway", Environment: "prod"},
	}}}}
	rec := httptest.NewRecorder()
	NewGitHubHandler(&fakeRepoReader{}, store, store).ServiceOptions(rec, httptest.NewRequest(http.MethodGet, "/api/github/service-options?cluster_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var resp struct {
		Data []model.ConditionServiceOption `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 2 || resp.Data[0].Name != "checkout" || len(resp.Data[0].Environments) != 2 || resp.Data[0].Environments[0] != "prod" || resp.Data[0].Environments[1] != "" {
		t.Errorf("两个环境的带选项：%+v", resp.Data)
	}
	if resp.Data[1].Name != "gateway" || resp.Data[1].Environments == nil || len(resp.Data[1].Environments) != 0 {
		t.Errorf("只有一个环境：空数组：%+v", resp.Data[1])
	}
	contract.AssertResponse(t, http.MethodGet, "/api/github/service-options", http.StatusOK, rec.Body.Bytes())

	rec = httptest.NewRecorder()
	NewGitHubHandler(&fakeRepoReader{}, store, store).ServiceOptions(rec, httptest.NewRequest(http.MethodGet, "/api/github/service-options", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("缺 cluster_id：%d", rec.Code)
	}
	// 拿不到快照的（没有快照来源）：空列表
	plain := &fakeRepoServiceStore{}
	rec = httptest.NewRecorder()
	NewGitHubHandler(&fakeRepoReader{}, plain, plain).ServiceOptions(rec, httptest.NewRequest(http.MethodGet, "/api/github/service-options?cluster_id=c1", nil))
	if rec.Code != http.StatusOK || rec.Body.String() == "" || !json.Valid(rec.Body.Bytes()) {
		t.Errorf("没有快照来源：%d %s", rec.Code, rec.Body)
	}
}
