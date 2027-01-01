package code

import (
	"context"
	"net/http"
	"strings"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// IncidentInvestigations 一起事件最近一次调查（service.Query 满足）
type IncidentInvestigations interface {
	GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error)
}

// CodeFixesHandler 调查结论里的代码修改建议，对着原文写成「− / +」。要 ai.analyze（建议是模型写的）；原文另按 code.read 判。
// 读原文要调代码托管，与调查结果分开取，不拖慢结论
type CodeFixesHandler struct {
	incidents IncidentInvestigations
	code      CodeLocate
}

// NewCodeFixesHandler 创建；code 为 nil 时只给建议本身
func NewCodeFixesHandler(incidents IncidentInvestigations, code CodeLocate) *CodeFixesHandler {
	return &CodeFixesHandler{incidents: incidents, code: code}
}

// List GET /api/v2/aiops/incidents/{id}/code-fixes
func (h *CodeFixesHandler) List(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return
	}
	inv, err := h.incidents.GetIncidentInvestigation(r.Context(), id, nil) // 只用结论，不用步骤
	if err != nil {
		handler.WriteInternalError(w, "读取调查结果失败", err)
		return
	}
	fixes := inv.Findings.CodeFixes
	out := model.CodeFixList{Items: make([]model.CodeFixView, 0, len(fixes))}
	if h.code == nil || !handler.CallerCan(r, middleware.PermCodeRead) {
		for _, f := range fixes {
			out.Items = append(out.Items, model.CodeFixView{InvestigationCodeFix: f, Lines: []model.CodeFixLine{}, NoDiff: model.CodeFixUnreadable})
		}
		handler.WriteJSON(w, http.StatusOK, out)
		return
	}
	read := h.code.FixLines(r.Context(), fixes)
	repos, targets := []string{}, []string{}
	for repo, at := range read.PrivateReads {
		repos, targets = append(repos, repo), append(targets, at...)
	}
	if len(repos) > 0 {
		auditPrivate(r, "", strings.Join(repos, ","), strings.Join(targets, ";"))
	}
	out.Items = append(out.Items, read.Items...)
	handler.WriteJSON(w, http.StatusOK, out)
}
