package settings

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/store/database"
)

// 连接状态、发起连接（已装过 / 还没装）、安装回跳、断开的响应与规格一致
func TestGitHubConnectionEndpoints_MatchSpec(t *testing.T) {
	call := func(h http.HandlerFunc, method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(method, path, nil))
		return rec
	}

	gh := &fakeGitHub{owner: "example-org", accounts: map[int64]string{7: "example-org"}}
	store := &fakeGitHubStore{}
	h := NewGitHubHandler(gh, store, store)

	for _, rec := range []*httptest.ResponseRecorder{
		call(h.Connection, http.MethodGet, "/api/github/connection"),
		call(GitHubNotConfigured, http.MethodGet, "/api/github/connection"),
	} {
		contract.AssertValid(t, http.MethodGet, "/api/github/connection", rec.Code, rec.Body.Bytes())
	}

	rec := call(h.Connect, http.MethodPost, "/api/github/connect")
	if rec.Code != http.StatusOK {
		t.Fatalf("connect（还没装）：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/github/connect", rec.Code, rec.Body.Bytes())

	gh.installations = []github.Installation{{InstallationID: 7, AccountLogin: "example-org"}}
	rec = call(h.Connect, http.MethodPost, "/api/github/connect")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connected":true`) {
		t.Fatalf("connect（已装过）：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/github/connect", rec.Code, rec.Body.Bytes())

	rec = postCallback(h, `{"installationId":7,"setupAction":"install"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("callback：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodPost, "/api/github/callback", rec.Code, rec.Body.Bytes())

	store.saved = &database.GitHubInstallation{InstallationID: 7, AccountLogin: "example-org"}
	rec = call(h.Connection, http.MethodGet, "/api/github/connection")
	contract.AssertResponse(t, http.MethodGet, "/api/github/connection", rec.Code, rec.Body.Bytes())

	rec = call(h.Disconnect, http.MethodDelete, "/api/github/disconnect")
	contract.AssertValid(t, http.MethodDelete, "/api/github/disconnect", rec.Code, rec.Body.Bytes())

	rec = postCallback(h, `{"installationId":0}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺 installationId：%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodPost, "/api/github/callback", rec.Code, rec.Body.Bytes())
}
