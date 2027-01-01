package overview

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// OverviewBriefHandler 总览简报
type OverviewBriefHandler struct {
	briefs insight.BriefBuilder
}

// NewOverviewBriefHandler 创建总览简报 Handler
func NewOverviewBriefHandler(briefs insight.BriefBuilder) *OverviewBriefHandler {
	return &OverviewBriefHandler{briefs: briefs}
}

// Brief GET /api/v2/overview/brief?cluster_id=&tz=：tz 是看的人的时区（IANA 名，缺省 UTC），只用来按日历切「最近 7 天」
func (h *OverviewBriefHandler) Brief(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	loc, ok := handler.ViewerZone(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "tz 要用 IANA 时区名，如 Asia/Tokyo")
		return
	}
	// 调查那一句是大模型写的话：与调查接口同一个权限
	withInvestigation := middleware.Allowed(middleware.GetPrincipal(r.Context()).Level, middleware.PermAIAnalyze)
	out, err := h.briefs.Brief(r.Context(), clusterID, time.Now().In(loc), withInvestigation)
	switch {
	case errors.Is(err, insight.ErrNotReady):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "这个集群还没有数据")
	case err != nil:
		handler.WriteInternalError(w, "生成简报失败", err)
	default:
		if out.Lead != nil {
			out.Lead.Incident.Incident = incidentFor(r, out.Lead.Incident.Incident)
		}
		for i := range out.Others {
			out.Others[i].Incident = incidentFor(r, out.Others[i].Incident)
		}
		handler.WriteJSON(w, http.StatusOK, out)
	}
}

// incidentFor 看的人没有权限的几样去掉：操作人、告警条件的细节（与事件列表同一套）
func incidentFor(r *http.Request, inc *aiops.Incident) *aiops.Incident {
	viewer, _ := middleware.GetUserID(r.Context())
	inc = inc.ForViewer(viewer)
	if handler.CanSeeOperators(r) {
		inc = inc.WithOperatorNames(middleware.NamesForPages(r.Context()))
	} else {
		inc = inc.WithoutOperators()
	}
	if !handler.CanSeeConditionSpecifics(r) {
		inc = inc.WithoutNotifySettings()
	}
	if !handler.CanReadTraceContent(r) {
		inc = inc.WithoutPeers()
	}
	return inc
}
