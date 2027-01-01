package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeMiddleware struct {
	asked string
	err   error
}

func (f *fakeMiddleware) ListMiddleware(_ context.Context, clusterID string) (*model.MiddlewareList, error) {
	f.asked = clusterID
	list := &model.MiddlewareList{UnmatchedKeys: []string{}, State: model.MiddlewareNone, Systems: []model.MiddlewareSystem{}}
	list.Insight = insight.OfMiddleware(list)
	return list, f.err
}

func TestMiddlewareSystems_Responses(t *testing.T) {
	const path = "/api/v2/observe/middleware"
	for name, tc := range map[string]struct {
		query string
		err   error
		want  int
	}{
		"有":       {"?cluster_id=c1", nil, http.StatusOK},
		"没有写哪个集群": {"", nil, http.StatusBadRequest},
		"还没有收到过":  {"?cluster_id=c1", model.ErrSnapshotNotReady, http.StatusNotFound},
		"读不了":     {"?cluster_id=c1", errors.New("down"), http.StatusInternalServerError},
	} {
		f, rec := &fakeMiddleware{err: tc.err}, httptest.NewRecorder()
		NewMiddlewareSystemsHandler(f).List(rec, httptest.NewRequest(http.MethodGet, path+tc.query, nil))
		if rec.Code != tc.want || tc.query != "" && f.asked != "c1" {
			t.Errorf("%s：%d（问的集群 %q）%s", name, rec.Code, f.asked, rec.Body)
			continue
		}
		if tc.want == http.StatusInternalServerError { // 规格只写读得到与写得清原因的几种
			continue
		}
		contract.AssertValid(t, http.MethodGet, path, rec.Code, rec.Body.Bytes()) // 每个属性都出现过一次的在 service/query 那边核
	}
}

// 规格里的状态代号与代码里的是同一组
func TestMiddlewareStatus_MatchesSpec(t *testing.T) {
	spec, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	var inSpec []string
	for _, code := range spec.Components.Schemas["MiddlewareStatus"].Value.Properties["code"].Value.Enum {
		inSpec = append(inSpec, code.(string))
	}
	if inCode := model.MiddlewareStatusCodes(); !slices.Equal(inSpec, inCode) {
		t.Errorf("规格 %v\n代码 %v", inSpec, inCode)
	}
}

// 应用写的地址是链路里的内容：没有 traces.read 的看不到，并写明没有给
func TestMiddlewareSystems_HidesAddresses(t *testing.T) {
	rec := httptest.NewRecorder()
	NewMiddlewareSystemsHandler(addressed{}).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/middleware?cluster_id=c1", nil))
	if body := rec.Body.String(); strings.Contains(body, "example.com") || !strings.Contains(body, `"addressHidden":true`) || !strings.Contains(body, `"service":"checkout"`) {
		t.Errorf("%s", body)
	}
}

type addressed struct{}

func (addressed) ListMiddleware(context.Context, string) (*model.MiddlewareList, error) {
	return &model.MiddlewareList{UnmatchedKeys: []string{}, Systems: []model.MiddlewareSystem{{TracesOnly: &model.MiddlewareTracesOnly{Address: "db.example.com:4000"},
		Users: []model.MiddlewareUser{{Service: "checkout", Addresses: []string{"db.example.com:4000"}}}}}}, nil
}
