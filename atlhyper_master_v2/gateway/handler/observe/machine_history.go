package observe

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/machine"
)

// MachineHistory GET /api/v2/machines/{id}/history：一台不在 K8s 里的机器的指标历史，与节点的同一个样子。
// 快照里不带它们的时序：最近几天的经 Station 查，更早的由主控存着的回答
func (h *NodeMetricsHandler) MachineHistory(w http.ResponseWriter, r *http.Request) {
	detail, ok := h.machine(w, r)
	if !ok {
		return
	}
	span, stored, ok := historySpan(w, r, 24)
	if !ok {
		return
	}
	host := machine.HostID(detail.Machine.Name)
	if stored {
		h.writeStored(w, r, detail.ClusterID, host, span)
		return
	}
	res := model.NodeMetricsHistoryResponse{NodeName: host, Start: span.start, End: span.end, NICDrops: []model.NICDropMark{}, HistorySpan: model.HistorySpan{Source: model.HistoryLive}}
	h.getHistoryFromCH(w, r, detail.ClusterID, res, span)
}

// chartSpan 看哪一段：写明的 start 到 end，或最近 hours 小时
type chartSpan struct {
	start, end time.Time
	fixed      bool
}

func (s chartSpan) minutes() int { return int(s.end.Sub(s.start).Minutes()) }

// requestedSpan 请求里要的一段，最多 8 天；写得不对时已经答了 400
func requestedSpan(w http.ResponseWriter, r *http.Request, defHours int) (chartSpan, bool) {
	span, ok := anySpan(w, r, time.Now(), defHours)
	return span, ok && span.atMost(w, command.MaxCapacitySince)
}

// historySpan 有更长历史的接口要的一段：现查够不着的 stored 为真，由主控存着的回答，最长 1 年
func historySpan(w http.ResponseWriter, r *http.Request, defHours int) (span chartSpan, stored, ok bool) {
	now := time.Now()
	if span, ok = anySpan(w, r, now, defHours); !ok {
		return span, false, false
	}
	if span.beyondLive(now) {
		return span, true, span.atMost(w, history.KeepDays)
	}
	return span, false, span.atMost(w, command.MaxCapacitySince)
}

// beyondLive 起点早于 8 天：ClickHouse 里没有了
func (s chartSpan) beyondLive(now time.Time) bool {
	return s.start.Before(now.Add(-command.MaxCapacitySince))
}

// anySpan 请求里要的一段，多长都行；写得不对时已经答了 400
func anySpan(w http.ResponseWriter, r *http.Request, now time.Time, defHours int) (chartSpan, bool) {
	params := command.TimeWindow{StartTime: r.URL.Query().Get("start"), EndTime: r.URL.Query().Get("end")}
	if params.StartTime == "" && params.EndTime == "" {
		return chartSpan{start: now.Add(-time.Duration(windowHoursParamMinutes(r, "hours", defHours)) * time.Minute), end: now}, true
	}
	if err := params.Validate(); err != nil {
		writeInvalidQuery(w, err.Error())
		return chartSpan{}, false
	}
	start, end := params.Range(now, 0)
	return chartSpan{start: start, end: end, fixed: true}, true
}

// atMost 写明起止的不长过 most；长了的已经答了 400
func (s chartSpan) atMost(w http.ResponseWriter, most time.Duration) bool {
	if !s.fixed || s.end.Sub(s.start) <= most {
		return true
	}
	writeInvalidQuery(w, fmt.Sprintf("最多看 %d 天", most/(24*time.Hour)))
	return false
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
