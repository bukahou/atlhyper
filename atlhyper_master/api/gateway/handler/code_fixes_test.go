package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

type fixedInvestigation struct {
	out *model.IncidentInvestigation
	err error
}

func (f fixedInvestigation) GetIncidentInvestigation(context.Context, string, func(string) bool) (*model.IncidentInvestigation, error) {
	return f.out, f.err
}

func TestCodeFixes(t *testing.T) {
	const path = "/api/v2/aiops/incidents/{id}/code-fixes"
	inv := &model.IncidentInvestigation{Findings: model.InvestigationFindings{InvestigationCodeColumns: model.InvestigationCodeColumns{CodeFixes: []model.InvestigationCodeFix{
		{Key: "k", Repo: "example-org/example-repo", Path: "shop/items.go", StartLine: 4, EndLine: 4, Title: "改", Rationale: "因为", Suggestion: "return items[n-1]", Revision: strings.Repeat("a", 40), URL: "https://github.com/example-org/example-repo"}}}}}
	for _, c := range []struct {
		name  string
		inv   fixedInvestigation
		code  CodeLocate
		level int
		want  int
		has   string
	}{
		{"对着原文写成改动", fixedInvestigation{out: inv}, &fakeLocate{}, middleware.RoleOperator, http.StatusOK, `"op":"del","line":4,"text":"return items[n]"`},
		{"没有 code.read：只给建议，不给原文", fixedInvestigation{out: inv}, &fakeLocate{}, 0, http.StatusOK, `"lines":[],"noDiff":"unreadable"`},
		{"没接上代码托管", fixedInvestigation{out: inv}, nil, middleware.RoleOperator, http.StatusOK, `"noDiff":"unreadable"`},
		{"没有结论", fixedInvestigation{out: &model.IncidentInvestigation{}}, &fakeLocate{}, middleware.RoleOperator, http.StatusOK, `"items":[]`},
		{"读不到", fixedInvestigation{err: errors.New("db")}, &fakeLocate{}, middleware.RoleOperator, http.StatusInternalServerError, ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.SetPathValue("id", "inc-1")
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: c.level}))
		rec := httptest.NewRecorder()
		NewCodeFixesHandler(c.inv, c.code).List(rec, req)
		if rec.Code != c.want || !strings.Contains(rec.Body.String(), c.has) {
			t.Errorf("%s：%d %s", c.name, rec.Code, rec.Body)
		}
		if c.has != "" && c.level > 0 && strings.Contains(c.has, "del") {
			contract.AssertResponse(t, http.MethodGet, path, http.StatusOK, rec.Body.Bytes())
		}
	}
}
