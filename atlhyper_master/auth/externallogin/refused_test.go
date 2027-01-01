package externallogin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/store/database"
)

// 没让进来的是哪个账号：有与没有两种回答都与规格一致；内容写坏了的当没有
func TestRefusedAccount_MatchesSpec(t *testing.T) {
	m := &ExternalLogin{cfg: Config{Providers: []Provider{{ID: "corp", DisplayName: "Corp"}, {ID: "google", DisplayName: "Google"}}}}
	told := httptest.NewRecorder()
	m.tellWhichAccount(told, &database.User{DisplayName: "Alice", Email: "alice@example.com", Upstream: "google"})
	ask := func(c *http.Cookie) string {
		t.Helper()
		req, rec := httptest.NewRequest(http.MethodGet, RefusedAccountPath, nil), httptest.NewRecorder()
		if c != nil {
			req.AddCookie(c)
		}
		m.RefusedAccount(rec, req)
		contract.AssertValid(t, http.MethodGet, RefusedAccountPath, http.StatusOK, rec.Body.Bytes())
		return rec.Body.String()
	}
	if got := ask(told.Result().Cookies()[0]); got != `{"message":"获取成功","data":{"name":"Alice","email":"alice@example.com","provider":"Google"}}`+"\n" {
		t.Error(got)
	}
	const none = `{"message":"获取成功","data":null}` + "\n"
	for _, c := range []*http.Cookie{nil, {Name: refusedCookie, Value: "not-base64!"}, {Name: refusedCookie, Value: "bm90IGpzb24"}} {
		if got := ask(c); got != none {
			t.Errorf("%v：%s", c, got)
		}
	}
}
