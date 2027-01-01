// atlhyper_master_v2/gateway/handler/event.go
// Event 查询 API Handler
// 实时 Events 通过 Query 层查询 DataHub
// 历史 Events 通过 Query 层查询 Database
package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/cluster"
)

// EventHandler Event Handler
type EventHandler struct {
	svc service.Query
}

// NewEventHandler 创建 EventHandler
func NewEventHandler(svc service.Query) *EventHandler {
	return &EventHandler{
		svc: svc,
	}
}

// List 列出事件
func (h *EventHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// 解析查询参数
	params := r.URL.Query()
	clusterID := params.Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "cluster_id required")
		return
	}

	source := params.Get("source") // realtime / history，默认 realtime

	if source == "history" {
		// 历史数据从 Database 查询
		h.listFromDatabase(w, r, clusterID)
	} else {
		// 实时数据从 Query 层查询
		h.listFromQuery(w, r, clusterID)
	}
}

// listFromQuery 从 Query 层查询实时 Events
func (h *EventHandler) listFromQuery(w http.ResponseWriter, r *http.Request, clusterID string) {
	params := r.URL.Query()

	opts := model.EventQueryOpts{}

	// 类型筛选
	if eventType := params.Get("type"); eventType != "" {
		opts.Type = eventType
	}

	// 时间范围
	if sinceStr := params.Get("since"); sinceStr != "" {
		if since, err := time.Parse(time.RFC3339, sinceStr); err == nil {
			opts.Since = since
		}
	}

	// 分页
	if limitStr := params.Get("limit"); limitStr != "" {
		if limit, err := strconv.Atoi(limitStr); err == nil {
			opts.Limit = limit
		}
	}
	if opts.Limit == 0 {
		opts.Limit = 100
	}

	if offsetStr := params.Get("offset"); offsetStr != "" {
		if offset, err := strconv.Atoi(offsetStr); err == nil {
			opts.Offset = offset
		}
	}

	// 实时事件就是快照里的这一类：还没上报过与资源列表一样 404 no_snapshot（不说成「没有事件」）
	snap, err := h.svc.GetSnapshot(r.Context(), clusterID)
	if err != nil {
		WriteInternalError(w, "读快照失败", err)
		return
	}
	if snap == nil {
		WriteViewError(w, http.StatusNotFound, CodeNoSnapshot, "这个集群还没有上报数据")
		return
	}

	events, total, err := h.svc.GetEvents(r.Context(), clusterID, opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query events")
		return
	}

	rows := convert.EventLogs(events, clusterID)
	collection := convert.ListCollectionOf(snap, cluster.StaleKindEvents, time.Now())
	writeJSON(w, http.StatusOK, model.EventListResponse{
		Events:     rows,
		Cards:      convert.EventCardsOf(rows),
		Total:      total,
		Source:     "realtime",
		Collection: &collection,
	})
}

// listFromDatabase 从 Database 查询历史 Events
func (h *EventHandler) listFromDatabase(w http.ResponseWriter, r *http.Request, clusterID string) {
	params := r.URL.Query()

	opts := database.EventQueryOpts{}

	// 分页
	if limitStr := params.Get("limit"); limitStr != "" {
		if limit, err := strconv.Atoi(limitStr); err == nil {
			opts.Limit = limit
		}
	}
	if opts.Limit == 0 {
		opts.Limit = 100
	}

	if offsetStr := params.Get("offset"); offsetStr != "" {
		if offset, err := strconv.Atoi(offsetStr); err == nil {
			opts.Offset = offset
		}
	}

	// 时间范围
	if sinceStr := params.Get("since"); sinceStr != "" {
		if since, err := time.Parse(time.RFC3339, sinceStr); err == nil {
			opts.Since = since
		}
	}

	// 类型筛选
	if eventType := params.Get("type"); eventType != "" {
		opts.Type = eventType
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	dbEvents, err := h.svc.ListEventHistory(ctx, clusterID, opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query events")
		return
	}

	total, err := h.svc.CountEventHistory(ctx, clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count events")
		return
	}

	rows := convert.EventLogsFromDB(dbEvents, clusterID)
	writeJSON(w, http.StatusOK, model.EventListResponse{
		Events: rows,
		Cards:  convert.EventCardsOf(rows),
		Total:  int(total),
		Source: "history",
		Limit:  opts.Limit,
		Offset: opts.Offset,
	})
}

// ListByResource 按资源查询事件
func (h *EventHandler) ListByResource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	params := r.URL.Query()
	clusterID := params.Get("cluster_id")
	kind := params.Get("kind")
	namespace := params.Get("namespace")
	name := params.Get("name")

	if clusterID == "" || kind == "" || name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "cluster_id, kind, name required")
		return
	}

	// 从 Query 层查询实时数据
	events, err := h.svc.GetEventsByResource(r.Context(), clusterID, kind, namespace, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query events")
		return
	}

	rows := convert.EventLogs(events, clusterID)
	writeJSON(w, http.StatusOK, model.EventListResponse{
		Events: rows,
		Cards:  convert.EventCardsOf(rows),
		Total:  len(events),
	})
}
