package aiops

import (
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
)

// Overview GET /api/v2/aiops/incidents/overview?cluster_id=&tz=：事件页的汇总。
// tz 是看的人的时区（IANA 名，如 Asia/Tokyo；缺省 UTC），只用来把「最近 7 天每天几起」按看的人的日历切
func (h *AIOpsIncidentHandler) Overview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clusterID := q.Get("cluster_id")
	if clusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id")
		return
	}
	loc := time.UTC
	if tz := q.Get("tz"); tz != "" {
		l, err := time.LoadLocation(tz)
		if err != nil || len(tz) > 64 {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "tz 要用 IANA 时区名，如 Asia/Tokyo")
			return
		}
		loc = l
	}
	out, err := h.svc.GetIncidentsOverview(r.Context(), clusterID, loc, time.Now())
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取事件汇总失败")
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "AIOps 没有开启")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
