// atlhyper_master_v2/gateway/handler/slo/slo_domains.go
// SLO 入口：列表 / 单个入口 / 历史。只管参数与响应，组装在查询层（service/query/sloview）
package slo

import (
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	slomodel "AtlHyper/model_v3/slo"
)

// sloWindowParam 统计窗口：time_range 直接指定一档（不在 slomodel.ViewWindows 里的返回错误，⛔ 不悄悄换成实时数据）；
// 给的是顶栏的时间范围（since 或 from / to）时换成其中的一档，note 说明怎么换的；都没给用默认窗口
func sloWindowParam(r *http.Request) (window, note string, err error) {
	q := r.URL.Query()
	if window = q.Get("time_range"); window != "" {
		if err := slomodel.CheckViewWindow(window); err != nil {
			return "", "", err
		}
		return window, slomodel.WindowExact, nil
	}
	if s := q.Get("since"); s != "" {
		d, err := command.ParseSince(s)
		if err != nil || d <= 0 {
			return "", "", errors.New("since 写法不对（如 1h、7d）")
		}
		window, note = slomodel.ViewWindowFor(d, true)
		return window, note, nil
	}
	if q.Get("from") != "" || q.Get("to") != "" {
		now := time.Now()
		from, to, err := handler.ParseTimeWindowUpTo(r, time.Hour, history.KeepDays, now)
		if err != nil {
			return "", "", err
		}
		window, note = slomodel.ViewWindowFor(to.Sub(from), now.Sub(to) <= time.Minute)
		return window, note, nil
	}
	return slomodel.DefaultWindow, slomodel.WindowExact, nil
}

// DomainsV2 GET /api/v2/slo/domains/v2：入口列表与从外面打开的结果，一张表
func (h *SLOHandler) DomainsV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	timeRange, note, err := sloWindowParam(r)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	clusterID, ok := requireCluster(w, r)
	if !ok {
		return
	}
	group, ok := handler.EnvGroupParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, handler.EnvGroupInvalid)
		return
	}
	resp, err := h.querySvc.GetSLOPage(r.Context(), clusterID, timeRange, group)
	if err != nil {
		sloLog.Error("组装 SLO 入口列表失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "读取 SLO 入口失败")
		return
	}
	resp.WindowNote = note
	handler.WriteJSON(w, http.StatusOK, resp)
}

// DomainHistory GET /api/v2/slo/domains/history
func (h *SLOHandler) DomainHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "host required")
		return
	}
	timeRange, _, err := sloWindowParam(r)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	clusterID, ok := requireCluster(w, r)
	if !ok {
		return
	}
	resp, err := h.querySvc.GetSLODomainHistory(r.Context(), clusterID, host, timeRange)
	if err != nil {
		sloLog.Error("组装 SLO 入口历史失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "读取 SLO 入口历史失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}

// DomainErrors GET /api/v2/slo/domains/errors：入口在查看窗口里的 5xx（与 4xx）按时间的分布（取快照，不另查 Agent）
func (h *SLOHandler) DomainErrors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "host required")
		return
	}
	timeRange, _, err := sloWindowParam(r)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	clusterID, ok := requireCluster(w, r)
	if !ok {
		return
	}
	resp, err := h.querySvc.GetSLODomainErrors(r.Context(), clusterID, host, timeRange)
	if err != nil {
		handler.WriteInternalError(w, "读取入口的 5xx 分布失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}
