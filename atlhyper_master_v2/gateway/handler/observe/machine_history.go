package observe

import (
	"math"
	"net/http"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
)

// MachineHistory GET /api/v2/machines/{id}/history：一台不在 K8s 里的机器的指标历史，与节点的同一个样子。
// 快照里不带它们的时序，都经 Station 查
func (h *NodeMetricsHandler) MachineHistory(w http.ResponseWriter, r *http.Request) {
	detail, ok := h.machine(w, r)
	if !ok {
		return
	}
	span, ok := requestedSpan(w, r, 24)
	if !ok {
		return
	}
	res := model.NodeMetricsHistoryResponse{NodeName: machine.HostID(detail.Machine.Name), Start: span.start, End: span.end, NICDrops: []model.NICDropMark{}}
	h.getHistoryFromCH(w, r, detail.ClusterID, res, span)
}

// chartSpan 看哪一段：写明的 start 到 end，或最近 hours 小时
type chartSpan struct {
	start, end time.Time
	fixed      bool
}

func (s chartSpan) minutes() int { return int(s.end.Sub(s.start).Minutes()) }

// requestedSpan 请求里要的一段；写得不对时已经答了 400
func requestedSpan(w http.ResponseWriter, r *http.Request, defHours int) (chartSpan, bool) {
	params := command.TimeWindow{StartTime: r.URL.Query().Get("start"), EndTime: r.URL.Query().Get("end")}
	if params.StartTime == "" && params.EndTime == "" {
		end := time.Now()
		return chartSpan{start: end.Add(-time.Duration(windowHoursParamMinutes(r, "hours", defHours)) * time.Minute), end: end}, true
	}
	if err := params.Validate(); err != nil {
		writeInvalidQuery(w, err.Error())
		return chartSpan{}, false
	}
	start, end := params.Range(time.Now(), 0)
	if end.Sub(start) > command.MaxCapacitySince {
		writeInvalidQuery(w, "最多看 8 天")
		return chartSpan{}, false
	}
	return chartSpan{start: start, end: end, fixed: true}, true
}

// window 问 Station 的时间参数。写明起止的另带一个够得着起点的 since：旧的 Station 只认它，多给的由 within 去掉；凑成整小时，缓存才用得上
func (s chartSpan) window() command.TimeWindow {
	if !s.fixed {
		return command.TimeWindow{Since: s.end.Sub(s.start).String()}
	}
	back := time.Duration(max(math.Ceil(time.Since(s.start).Hours()), 1)) * time.Hour
	return command.TimeWindow{Since: back.String(), StartTime: s.start.Format(time.RFC3339), EndTime: s.end.Format(time.RFC3339)}
}

// within 只留这一段里的点；头一格不满的（格子从起点之前算起）不要
func (s chartSpan) within(data map[string][]model.TimeSeriesPoint) {
	if !s.fixed {
		return
	}
	for key, points := range data {
		data[key] = slices.DeleteFunc(points, func(p model.TimeSeriesPoint) bool {
			at, err := time.Parse(time.RFC3339Nano, p.Timestamp)
			return err != nil || at.Before(s.start) || !at.Before(s.end)
		})
	}
}
