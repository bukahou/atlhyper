package observe

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 没选服务的链路列表给的是哪一种（traceList.Pick）
const (
	tracePickProblems = "problems" // 有问题的：失败的在前，然后是比平时慢的，最后是只有调用方的问题的
	tracePickSlowest  = "slowest"  // 没有失败的、也没有比平时慢的：最慢的那些
)

// traceRow 列表里的一条
type traceRow struct {
	apm.TraceSummary
	// SlowerThanUsual 经过的服务里有一个比它平时最慢的时候还慢（只在 problems=true 时判）
	SlowerThanUsual bool `json:"slowerThanUsual"`
}

// traceList 链路列表：快照直读与经指令通道同一种形状
type traceList struct {
	Traces []traceRow `json:"traces"`
	Total  int        `json:"total"`
	Pick   string     `json:"pick"`
}

type traceListResponse struct {
	Message string    `json:"message"`
	Data    traceList `json:"data"`
}

func traceRows(traces []apm.TraceSummary, slower bool) []traceRow {
	out := make([]traceRow, len(traces))
	for i, t := range traces {
		out[i] = traceRow{TraceSummary: t, SlowerThanUsual: slower}
	}
	return out
}

func plainTraceList(traces []apm.TraceSummary, total int) traceList {
	return traceList{Traces: traceRows(traces, false), Total: total}
}

// traceProblems 没选服务时的链路列表：先给失败的，再给比平时慢的（各最多 limit 的一半，都是慢的在前）；一条都没有时给最慢的。
// 都经 Agent 查：快照里只有最近几百条，请求多的时候失败的那几条不一定在里面
func (h *ObserveHandler) traceProblems(w http.ResponseWriter, r *http.Request, clusterID string) {
	p := traceListParams(r)
	if p.Service != "" {
		writeInvalidQuery(w, "problems 只在不选服务时用")
		return
	}
	q := r.URL.Query()
	window, ttl, msg := traceWindow(q.Get("time_range"), q.Get("start_time"), q.Get("end_time"))
	if msg != "" {
		writeInvalidQuery(w, msg)
		return
	}
	if window == nil {
		window, ttl = &command.TimeWindow{Since: "15m"}, 30*time.Second
	}
	p.TimeWindow, p.Sort = *window, command.TraceSortDurationDesc
	lines, err := h.slowLines(r.Context(), clusterID, p.Scope())
	if err != nil {
		handler.WriteInternalError(w, "读各服务平时的范围失败", err)
		return
	}
	half := p
	half.Limit = max(1, p.Limit/2)
	var failed, slow []apm.TraceSummary
	var failedErr, slowErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		q := half
		q.TraceProblemParams = command.TraceProblemParams{Problem: command.TraceProblemFailed}
		failedErr = h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, q, ttl, &failed)
	})
	if len(lines) > 0 {
		wg.Go(func() {
			q := half
			q.TraceProblemParams = command.TraceProblemParams{Problem: command.TraceProblemSlow, SlowOver: lines}
			slowErr = h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, q, ttl, &slow)
		})
	}
	wg.Wait()
	for _, err := range []error{failedErr, slowErr} {
		if err != nil {
			writeQueryError(w, err)
			return
		}
	}
	if rows := problemRows(failed, slow, lines); len(rows) > 0 {
		handler.WriteJSON(w, http.StatusOK, traceListResponse{Message: "获取成功", Data: traceList{Traces: rows, Total: len(rows), Pick: tracePickProblems}})
		return
	}
	var slowest []apm.TraceSummary
	if err := h.queries.RunInto(r.Context(), clusterID, command.ActionQueryTraces, p, ttl, &slowest); err != nil {
		writeQueryError(w, err)
		return
	}
	out := plainTraceList(slowest, len(slowest))
	out.Pick = tracePickSlowest
	handler.WriteJSON(w, http.StatusOK, traceListResponse{Message: "获取成功", Data: out})
}

// problemRows 失败的在前，然后是比平时慢的，最后是出的错全是调用方的问题的（4xx、AtlHyper 的 AI 调工具被退回重来的：
// 与错误页同一个规矩，服务端的在前；同一条只列一次）。旧版 Agent 不认这两个条件、多给的在这里去掉
func problemRows(failed, slow []apm.TraceSummary, lines []command.TraceSlowLine) []traceRow {
	var bad, late, callers []apm.TraceSummary
	for _, t := range failed {
		switch {
		case t.HasError && t.ErrorClass == apm.ErrorClassClient:
			callers = append(callers, t)
		case t.HasError:
			bad = append(bad, t)
		}
	}
	lowest := map[string]float64{} // 链路只带服务名：同名的几个取最低的那条线
	for _, l := range lines {
		if ms, ok := lowest[l.Service]; !ok || l.Ms < ms {
			lowest[l.Service] = l.Ms
		}
	}
	for _, t := range slow {
		if t.HasError {
			continue // 失败的已经在前面了
		}
		for _, s := range t.Services {
			if ms, ok := lowest[s]; ok && t.DurationMs >= ms {
				late = append(late, t)
				break
			}
		}
	}
	return slices.Concat(traceRows(bad, false), traceRows(late, true), traceRows(callers, false))
}

// slowLines 各服务处理一次请求超过多久算比平时慢：它的 P99 平时最高到多少（引擎的基线，还没学好的不给）；只要 scope 里的
func (h *ObserveHandler) slowLines(ctx context.Context, clusterID string, scope apm.ServiceScope) ([]command.TraceSlowLine, error) {
	snap, err := h.querySvc.GetSnapshot(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	var out []command.TraceSlowLine
	for _, a := range servicesOf(snap) {
		if !scope.Matches(a.Namespace, a.Environment) {
			continue
		}
		ranges, err := h.querySvc.ServiceUsualRanges(ctx, clusterID, a.Namespace, a.Name, &a.Environment)
		if err != nil {
			return nil, err
		}
		for _, rg := range ranges {
			if rg.Metric == aiops.MetricAPMP99Latency && !rg.Learning && rg.High > 0 {
				out = append(out, command.TraceSlowLine{Service: a.Name, Namespace: a.Namespace, Env: a.Environment, Ms: rg.High})
			}
		}
	}
	// 顺序固定（同一份条件落到同一份缓存）
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Service+"/"+a.Namespace+"/"+a.Env < b.Service+"/"+b.Namespace+"/"+b.Env
	})
	return out[:min(len(out), command.MaxTraceSlowLines)], nil
}

func servicesOf(snap *cluster.ClusterSnapshot) []apm.APMService {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	return snap.OTel.APMServices
}
