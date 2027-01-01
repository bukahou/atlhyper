package code

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/code/codechanges"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

type fakeCodeChanges struct{ q codechanges.Query }

func (f *fakeCodeChanges) Changes(_ context.Context, q codechanges.Query) (*model.CodeChanges, error) {
	f.q = q
	if q.Service == "" {
		return nil, codechanges.ErrInvalidQuery
	}
	commit := model.CodeCommit{SHA: "2222222", Title: "修 B", Author: "bob", At: "2026-12-03T02:00:00Z", URL: "https://github.example/c/2"}
	return &model.CodeChanges{Repo: "team/web", Method: model.CodeByRelease, From: "2026-12-03T00:00:00Z", To: "2026-12-03T06:00:00Z",
		Releases: []model.CodeRelease{{At: "2026-12-03T04:00:00Z", Workload: "shop/deployment/web", Container: "app", FromImage: "team/web:dev-aaaaaaa",
			ToImage: "team/web:dev-bbbbbbb", Commits: []model.CodeCommit{commit}, Truncated: false}},
		Commits: []model.CodeCommit{commit}}, nil
}

func TestCodeChanges_Responses(t *testing.T) {
	f := &fakeCodeChanges{}
	h := NewCodeChangesHandler(f)
	serve := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Changes(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	rec := serve("/api/v2/code/changes?cluster_id=c1&namespace=shop&service=web&from=2026-12-03T00:00:00Z&to=2026-12-03T06:00:00Z")
	if rec.Code != http.StatusOK || f.q.Service != "web" || f.q.Namespace != "shop" || f.q.To.Hour() != 6 {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, f.q)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/code/changes", http.StatusOK, rec.Body.Bytes())
	if rec := serve("/api/v2/code/changes?cluster_id=c1&namespace=shop"); rec.Code != http.StatusBadRequest {
		t.Errorf("缺服务：%d", rec.Code)
	}
	if rec := serve("/api/v2/code/changes?cluster_id=c1&namespace=shop&service=web&from=bad"); rec.Code != http.StatusBadRequest {
		t.Errorf("时间不对：%d", rec.Code)
	}
	if rec := httptest.NewRecorder(); true {
		NewCodeChangesHandler(nil).Changes(rec, httptest.NewRequest(http.MethodGet, "/api/v2/code/changes", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("没接上：%d", rec.Code)
		}
	}
}

// release_only 在规格里是 boolean：各种布尔写法都按布尔解析，认不出的值是参数错误（不静默当成 false）
func TestCodeChanges_ReleaseOnly(t *testing.T) {
	cases := []struct {
		raw      string
		want     bool
		badParam bool
	}{
		{raw: "", want: false},
		{raw: "true", want: true},
		{raw: "True", want: true},
		{raw: "TRUE", want: true},
		{raw: "1", want: true},
		{raw: "t", want: true},
		{raw: "false", want: false},
		{raw: "False", want: false},
		{raw: "0", want: false},
		{raw: "yes", badParam: true},
		{raw: "tru", badParam: true},
		{raw: "2", badParam: true},
	}
	for _, tc := range cases {
		t.Run("release_only="+tc.raw, func(t *testing.T) {
			f := &fakeCodeChanges{}
			rec := httptest.NewRecorder()
			path := "/api/v2/code/changes?cluster_id=c1&namespace=shop&service=web"
			if tc.raw != "" {
				path += "&release_only=" + tc.raw
			}
			NewCodeChangesHandler(f).Changes(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if tc.badParam {
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("写错的值应是参数错误：%d %s", rec.Code, rec.Body)
				}
				var body handler.ViewError
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != handler.CodeInvalidParams {
					t.Fatalf("应带 invalid_params：%s", rec.Body)
				}
				if f.q.Service != "" {
					t.Errorf("参数错误时不该查：%+v", f.q)
				}
				return
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if f.q.ReleaseOnly != tc.want {
				t.Errorf("ReleaseOnly = %v，应为 %v", f.q.ReleaseOnly, tc.want)
			}
		})
	}
}

type failingCodeChanges struct{ err error }

func (f failingCodeChanges) Changes(context.Context, codechanges.Query) (*model.CodeChanges, error) {
	return nil, f.err
}

// 内部出错：响应只给一句说明（带 internal），原因记进日志
func TestCodeChanges_InternalErrorIsLogged(t *testing.T) {
	var buf bytes.Buffer
	logger.Init(logger.Config{Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })

	rec := httptest.NewRecorder()
	h := NewCodeChangesHandler(failingCodeChanges{err: errors.New("读仓库对应关系: placeholder-db-locked")})
	h.Changes(rec, httptest.NewRequest(http.MethodGet, "/api/v2/code/changes?cluster_id=c1&namespace=shop&service=web", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body handler.ViewError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != handler.CodeInternal || strings.Contains(rec.Body.String(), "placeholder-db-locked") {
		t.Errorf("响应应只有说明与 internal：%s", rec.Body)
	}
	if !strings.Contains(buf.String(), "placeholder-db-locked") {
		t.Errorf("原因应记进日志：%q", buf.String())
	}
}
