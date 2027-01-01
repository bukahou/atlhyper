// atlhyper_master_v2/gateway/handler/aiops_incident.go
// AIOps 事件 API Handler
package aiops

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// AIOpsIncidentHandler AIOps 事件 Handler
type AIOpsIncidentHandler struct {
	svc service.Query
}

// NewAIOpsIncidentHandler 创建 Handler
func NewAIOpsIncidentHandler(svc service.Query) *AIOpsIncidentHandler {
	return &AIOpsIncidentHandler{svc: svc}
}

// List 事件列表
// GET /api/v2/aiops/incidents?cluster={id}&state={state}&severity={severity}&from={time}&to={time}&limit={n}&offset={n}
func (h *AIOpsIncidentHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	q := r.URL.Query()
	// 集群参数叫 cluster_id（与其它接口一致）；旧写法 cluster 仍认
	clusterID := q.Get("cluster_id")
	if clusterID == "" {
		clusterID = q.Get("cluster")
	}
	opts := aiops.IncidentQueryOpts{
		ClusterID: clusterID,
		State:     q.Get("state"),
		Severity:  q.Get("severity"),
		// 拓扑归并：grouped=true 时受影响事件折叠到源头的 impacted 里，不单独列出
		Grouped: q.Get("grouped") == "true",
		// 事件页：开了好几天、还没好的不被后来已经好了的压到下面
		ActiveFirst: q.Get("active_first") == "true",
	}
	// 筛选：phase=active|resolved、owner=none（进行中且没人认领）、postmortem=pending（已恢复、复盘没完成）；别的值一律拒绝
	switch phase := q.Get("phase"); phase {
	case "", aiops.PhaseActive, aiops.PhaseResolved:
		opts.Phase = phase
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "phase 只能是 active 或 resolved")
		return
	}
	switch q.Get("owner") {
	case "":
	case "none":
		opts.Unowned = true
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "owner 只能是 none")
		return
	}
	switch q.Get("postmortem") {
	case "":
	case "pending":
		opts.PostmortemPending = true
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "postmortem 只能是 pending")
		return
	}

	switch q.Get("cause") {
	case "":
	case "unclear": // 查完了但没查清的
		opts.Unclear = true
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cause 只能是 unclear")
		return
	}
	switch q.Get("repeated") {
	case "", "false":
	case "true": // 反复出现的
		opts.Repeated = true
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "repeated 只能是 true")
		return
	}

	// expected=exclude 不列计划内的中断、only 只列、all 与不给都列；转成正常故障的不算计划内
	switch expected := q.Get("expected"); expected {
	case "", "all":
	case aiops.ExpectedExclude, aiops.ExpectedOnly:
		opts.Expected = expected
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "expected 只能是 exclude、only 或 all")
		return
	}

	if from := q.Get("from"); from != "" {
		if t, err := time.Parse(time.RFC3339, from); err == nil {
			opts.From = t
		}
	}
	if to := q.Get("to"); to != "" {
		if t, err := time.Parse(time.RFC3339, to); err == nil {
			opts.To = t
		}
	}
	if limit := q.Get("limit"); limit != "" {
		if n, err := strconv.Atoi(limit); err == nil && n > 0 {
			opts.Limit = n
		}
	}
	if offset := q.Get("offset"); offset != "" {
		if n, err := strconv.Atoi(offset); err == nil && n >= 0 {
			opts.Offset = n
		}
	}

	if opts.Limit == 0 {
		opts.Limit = 50
	}
	opts.Described = true

	incidents, total, err := h.svc.GetAIOpsIncidents(r.Context(), opts)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取事件失败")
		return
	}
	counts, err := h.svc.GetAIOpsIncidentCounts(r.Context(), opts.ClusterID, opts.Grouped)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "统计事件个数失败")
		return
	}

	planned, err := h.plannedRepeats(r, opts.ClusterID)
	if err != nil {
		handler.WriteInternalError(w, "读取计划内的中断失败", err)
		return
	}
	rows, err := h.withCauses(r, opts.ClusterID, withoutOperatorsUnless(r, ScaleIncidents(incidents)))
	if err != nil {
		handler.WriteInternalError(w, "读取各起事件的原因失败", err)
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]any{
		"message":           "获取成功",
		"data":              rows,
		"total":             total,
		"counts":            counts,
		"causesHidden":      !handler.CanReadInvestigation(r),
		"plannedRepeats":    planned,
		"repeatedDays":      model.IncidentRepeatedDays,
		"repeatedMin":       model.IncidentRepeatedMin,
		"repeatedAgainDays": model.IncidentRepeatedAgainDays,
	})
}

// Detail 事件详情
// GET /api/v2/aiops/incidents/{id}
func (h *AIOpsIncidentHandler) Detail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "missing incident id")
		return
	}

	detail, err := h.svc.GetAIOpsIncidentDetail(r.Context(), id)
	if err != nil {
		handler.WriteInternalError(w, "读取事件详情失败", err)
		return
	}
	if detail == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "incident not found")
		return
	}

	out := detailFor(r, detail)
	// 条件盯的对象：调用别人出的错，被调的路径按 traces.read 裁（与错误页同一条规则）
	target := h.svc.GetIncidentConditionTarget(r.Context(), &detail.Incident).ForReader(handler.CanReadTraceContent(r))
	actions := aiops.OwnerActionsFor(out.State, out.Owner, out.IsExpected(), handler.CanManageIncidents(r))
	out.NewUsual = out.NewUsual.ForViewer(handler.CanManageIncidents(r)) // out 是副本，不改原来那一份
	handler.WriteJSON(w, http.StatusOK, incidentDetailResponse{IncidentDetail: out, ConditionTarget: target, OwnerActions: actions})
}

// detailFor 按看的人的权限裁过的详情副本：操作人、告警条件的名字与阈值、调查过程里转述的模型内容（详情与时间线共用）
func detailFor(r *http.Request, detail *aiops.IncidentDetail) *aiops.IncidentDetail {
	viewer, _ := middleware.GetUserID(r.Context())
	out := ScaleIncidentDetail(detail).ForViewer(viewer)
	if handler.CanSeeOperators(r) {
		out = out.WithOperatorNames(middleware.NamesForPages(r.Context()))
	} else {
		out = out.WithoutOperators()
	}
	if !handler.CanSeeConditionSpecifics(r) {
		out = out.WithoutNotifySettings()
	}
	if !handler.CanReadInvestigation(r) {
		out = out.WithoutInvestigationText()
	}
	if !handler.CanReadTraceContent(r) {
		out = out.WithoutPeers()
	}
	return out
}

// incidentDetailResponse 事件详情 + 条件盯的对象（不是条件开的为 null）+ 看的人在处理人那一栏能做的动作
type incidentDetailResponse struct {
	*aiops.IncidentDetail
	ConditionTarget *model.ConditionTargetView  `json:"conditionTarget"`
	OwnerActions    []aiops.IncidentOwnerAction `json:"ownerActions"`
}

// Stats 事件统计
// GET /api/v2/aiops/incidents/stats?cluster={id}&period=7d
func (h *AIOpsIncidentHandler) Stats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	clusterID := handler.ClusterIDFromQuery(r)
	if clusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "missing cluster_id parameter")
		return
	}

	since := parsePeriod(r.URL.Query().Get("period"))

	stats, err := h.svc.GetAIOpsIncidentStats(r.Context(), clusterID, since)
	if err != nil {
		handler.WriteInternalError(w, "统计事件失败", err)
		return
	}

	handler.WriteJSON(w, http.StatusOK, stats)
}

// parsePeriod 解析时间周期字符串（如 "7d", "30d", "24h"）
func parsePeriod(period string) time.Time {
	now := time.Now()
	if period == "" {
		return now.AddDate(0, 0, -7) // 默认 7 天
	}

	if strings.HasSuffix(period, "d") {
		if days, err := strconv.Atoi(strings.TrimSuffix(period, "d")); err == nil {
			return now.AddDate(0, 0, -days)
		}
	}
	if strings.HasSuffix(period, "h") {
		if hours, err := strconv.Atoi(strings.TrimSuffix(period, "h")); err == nil {
			return now.Add(-time.Duration(hours) * time.Hour)
		}
	}

	return now.AddDate(0, 0, -7)
}

// withoutOperatorsUnless 按看的人填处理人是不是自己；看不到「谁做的」的人，列表里的处理人只留认领时间；
// 没有通知设置权限的人，条件开的事件不带条件名
func withoutOperatorsUnless(r *http.Request, list []*aiops.Incident) []*aiops.Incident {
	viewer, _ := middleware.GetUserID(r.Context())
	seeOperators, seeConditions, seePeers := handler.CanSeeOperators(r), handler.CanSeeConditionSpecifics(r), handler.CanReadTraceContent(r)
	names := middleware.NamesForPages(r.Context())
	out := make([]*aiops.Incident, len(list))
	for i, inc := range list {
		if inc == nil {
			continue
		}
		out[i] = inc.ForViewer(viewer)
		if seeOperators {
			out[i] = out[i].WithOperatorNames(names)
		} else {
			out[i] = out[i].WithoutOperators()
		}
		if !seeConditions {
			out[i] = out[i].WithoutNotifySettings()
		}
		if !seePeers {
			out[i] = out[i].WithoutPeers()
		}
	}
	return out
}
