package observe

import (
	"encoding/json"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// machineLogsBody 查一台机器的日志。条件放请求体：关键词不进访问日志
type machineLogsBody struct {
	Source    string `json:"source,omitempty"` // journal / container / file
	Origin    string `json:"origin,omitempty"` // 具体哪一个：单元、容器的名字、文件的路径
	Level     string `json:"level,omitempty"`
	Query     string `json:"query,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Since     string `json:"since,omitempty"`
	StartTime string `json:"startTime,omitempty"`
	EndTime   string `json:"endTime,omitempty"`
}

// machineLogsPage 一页：Station 的结果，加上取的哪段时间、下一页从第几条起
type machineLogsPage struct {
	command.MachineLogs
	Window     logsWindow `json:"window"`
	NextOffset *int       `json:"nextOffset"` // 没有更早的、或已到 MaxRows 时为 null
	MaxRows    int        `json:"maxRows"`
}

// MachineLogs POST /api/v2/machines/{id}/logs/query：一台不在 K8s 里的机器的日志。与集群里应用的分开存，权限与容器日志同一级。
// 第一页另带柱图、各级别与各来源的条数；往后翻的不再数
func (h *NodeMetricsHandler) MachineLogs(w http.ResponseWriter, r *http.Request) {
	var body machineLogsBody
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeInvalidQuery(w, "invalid JSON body")
		return
	}
	detail, ok := h.machine(w, r)
	if !ok {
		return
	}
	asked := body
	asked.Query = "" // 关键词可能就是从日志里抄来的，不进审计
	middleware.RecordAuditCluster(r.Context(), detail.ClusterID)
	middleware.RecordAuditTarget(r.Context(), "", detail.Machine.Name)
	middleware.RecordAuditDetail(r.Context(), asked)
	times := command.QueryLogsParams{TimeWindow: command.TimeWindow{Since: body.Since, StartTime: body.StartTime, EndTime: body.EndTime}}
	window, msg := pinLogsWindow(&times, time.Now())
	if msg != "" {
		writeInvalidQuery(w, msg)
		return
	}
	params := command.QueryMachineLogsParams{Machine: detail.Machine.Name, TimeWindow: times.TimeWindow, Source: body.Source, Origin: body.Origin,
		Level: body.Level, Query: body.Query, Limit: body.Limit, Offset: body.Offset, Overview: body.Offset == 0}
	raw, err := h.queries.run(r.Context(), detail.ClusterID, command.ActionQueryMachineLogs, params, 0)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	page := machineLogsPage{Window: *window, MaxRows: command.MaxLogRows}
	if err := json.Unmarshal(raw, &page.MachineLogs); err != nil {
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 返回的日志无法解析")
		return
	}
	if next := params.Offset + len(page.Logs); len(page.Logs) > 0 && int64(next) < page.Total && next < command.MaxLogRows {
		page.NextOffset = &next
	}
	handler.WriteJSON(w, http.StatusOK, page)
}

// machine 路径里写的那一台；没有时已经写了响应
func (h *NodeMetricsHandler) machine(w http.ResponseWriter, r *http.Request) (*model.MachineDetail, bool) {
	detail, err := h.machines.GetMachine(r.Context(), r.PathValue("id"))
	switch {
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取机器失败")
		return nil, false
	case detail == nil:
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这台机器")
		return nil, false
	}
	return detail, true
}
