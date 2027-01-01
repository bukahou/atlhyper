package gateway

import (
	codeHandler "AtlHyper/atlhyper_master/api/gateway/handler/code"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// registerCodeRoutes 错误合并与代码：代码来源、改动，出错的地方对到哪段代码
func (r *Router) registerCodeRoutes() {
	errorGroupsH := codeHandler.NewErrorGroupsHandler(r.errorGroups)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/errors", errorGroupsH.List)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/errors/{fingerprint}", errorGroupsH.Detail)
	codeChangesH := codeHandler.NewCodeChangesHandler(r.codeChanges)
	r.route(mGet, pCodeRead, "/api/v2/code/changes", codeChangesH.Changes)
	codeSourcesH := codeHandler.NewCodeSourcesHandler(r.codeSources)
	r.route(mGet, pCodeRead, "/api/v2/code/sources", codeSourcesH.List)
	r.route(mGet, pCodeRead, "/api/v2/code/sources/{namespace}/{name}", codeSourcesH.Detail)
	r.routeAudited(mPut, pGitHubManage, "/api/v2/code/registrations", "update", database.AuditResourceCodeRegistration, codeSourcesH.Register)
	r.routeAudited(mDelete, pGitHubManage, "/api/v2/code/registrations/{namespace}/{name}", "delete", database.AuditResourceCodeRegistration, codeSourcesH.Unregister)
	codeLocateH := codeHandler.NewCodeLocateHandler(r.codeLocate)
	r.agentRoute(mGet, pCodeRead, "/api/v2/errors/{fingerprint}/code", codeLocateH.ErrorCode)
	r.routeAuditedOnDemand(mGet, pCodeRead, "/api/v2/code/snippet", "read", database.AuditResourceCodeSnippet, codeLocateH.Snippet)
	r.routeAuditedOnDemand(mGet, pCodeRead, "/api/v2/code/commits/{sha}", "read", database.AuditResourceCodeCommit, codeLocateH.Commit)
	r.route(mGet, pCodeRead, "/api/v2/code/history", codeLocateH.History)
	codeFixesH := codeHandler.NewCodeFixesHandler(r.service, r.codeLocate)
	r.routeAuditedOnDemand(mGet, middleware.Permission(model.InvestigationPermission), "/api/v2/aiops/incidents/{id}/code-fixes", "read", database.AuditResourceCodeSnippet, codeFixesH.List)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/errors/{fingerprint}/known", "update", "error_group", errorGroupsH.MarkKnown)
}
