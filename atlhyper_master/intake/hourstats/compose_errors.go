// compose_errors.go 错误合并：各种错误照旧由 Agent 查（要去重链路、取样例，合不出来），
// 其中各服务的入口请求数由存下的小时给 —— 它要把这段时间的全部请求数一遍，是几条里最重的。

package hourstats

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// errorGroups 错误合并的查询：能由各小时给出请求数时，让 Agent 不查那一条；ok 为假时照原样下发
func (s *Service) errorGroups(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error, bool) {
	var p command.QueryTracesParams
	if req.Action != command.ActionQueryTraces || req.Source != command.SourceWeb || command.ParseParams(req.Params, &p) != nil || p.Action() != command.TraceErrorGroups || p.NoRequests {
		return nil, nil, false
	}
	w, ok := windowOf(p.TimeWindow, s.now())
	if !ok {
		return nil, nil, false
	}
	step := p.StepSeconds
	if step == 0 {
		step = apm.ErrorGroupStep(w.to.Sub(w.from))
	}
	w.from = w.from.Truncate(time.Duration(step) * time.Second) // Agent 从整格开始数，请求数按同一段
	q := &question{span: w, parts: []string{apm.HourPartServices}}

	type gatherResult struct {
		h   *gathered
		err error
	}
	counts := make(chan gatherResult, 1)
	if gaps, covered := q.uncovered(s.has(req.ClusterID, q.parts)); !covered || !affordable(gaps) || !s.supports(req.ClusterID, groupRequests) {
		return nil, nil, false
	}
	go func() {
		h, err := s.gather(ctx, req, timeout, q)
		counts <- gatherResult{h, err}
	}()
	without := *req
	p.NoRequests = true
	without.Params = p.ToParams()
	res, err := counted{s}.ExecuteCommandSync(ctx, &without, timeout)
	if err != nil || !res.Success {
		return res, err, true
	}
	c := <-counts
	if c.err != nil {
		return nil, nil, false
	}
	var out apm.ErrorGroupsResult
	if json.Unmarshal([]byte(res.Output), &out) != nil {
		return nil, nil, false
	}
	if len(out.Groups) == 0 || len(out.ServiceEnvRequests) > 0 { // 没有出错；或旧版 Agent 不认 no_requests、自己带了
		return res, nil, true
	}
	out.ServiceRequests, out.ServiceEnvRequests = requestsOf(c.h)
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, nil, false
	}
	patched := *res
	patched.Output = string(raw)
	return &patched, nil, true
}

// requestsOf 各服务的入口请求数：按服务名的合计，与按（命名空间，服务名，环境）分开的
func requestsOf(g *gathered) (map[string]int64, []apm.ServiceRequestCount) {
	byName, byRef := map[string]int64{}, map[apm.ServiceRef]int64{}
	_ = g.eachService(func(s *apm.HourService) error {
		byName[s.Name] += s.Count
		byRef[refOf(s)] += s.Count
		return nil
	})
	rows := make([]apm.ServiceRequestCount, 0, len(byRef))
	for ref, n := range byRef {
		rows = append(rows, apm.ServiceRequestCount{Namespace: ref.Namespace, Service: ref.Name, Environment: ref.Environment, Count: n})
	}
	slices.SortFunc(rows, func(a, b apm.ServiceRequestCount) int {
		return cmp.Or(strings.Compare(a.Service, b.Service), strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Environment, b.Environment))
	})
	return byName, rows
}
