package genai

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
)

var log = logger.Module("GenAI")

// OwnRecords AtlHyper 自己不在链路里的两样：经 MCP 的工具调用（审计）、沿用上一份结论的次数（事件时间线）；investigate/ai/ownrecords 满足
type OwnRecords interface {
	MCPToolCalls(ctx context.Context, q model.GenAIOwnQuery) ([]model.GenAIMCPCall, error)
	ReusedConclusions(ctx context.Context, q model.GenAIOwnQuery) (model.GenAIReusedConclusions, error)
}

// OwnTools AtlHyper 自己：链路里报的身份、现在的工具清单（没被用过的也列）、不在链路里的记录
type OwnTools struct {
	Self    model.ServiceIdentity
	Tools   []model.GenAIOwnTool
	Records OwnRecords
}

// SetOwn 接上 AtlHyper 自己的工具（不接时「按工具」只有链路里见过的）
func (s *Service) SetOwn(own OwnTools) { s.own = own }

// tools 「按工具」一栏：链路里的取自汇总已经查到的那一份（不另问 Agent），MCP 的与沿用结论的次数从库里读
func (s *Service) tools(ctx context.Context, clusterID string, calls *apm.GenAICallList, daily []apm.GenAIDailyUsage, q model.GenAIOwnQuery, filter model.GenAIUsesFilter) model.GenAITools {
	var mcp []model.GenAIMCPCall
	var reused *model.GenAIReusedConclusions
	unavailable := false
	if s.own.Records != nil && includesMCP(s.own.Self, filter) {
		var err error
		if mcp, err = s.own.Records.MCPToolCalls(ctx, q); err != nil {
			log.Warn("读经 MCP 的工具调用失败，按工具的统计里没有它们", "cluster", clusterID, "err", err)
			unavailable = true
		}
		if r, err := s.own.Records.ReusedConclusions(ctx, q); err != nil {
			log.Warn("读沿用上一份结论的次数失败", "cluster", clusterID, "err", err)
		} else {
			reused = &r
		}
	}
	out := BuildTools(calls, seenSelf(s.own.Self, calls, daily), filter, s.own.Self, s.own.Tools, mcp)
	out.MCPUnavailable, out.ReusedConclusions = unavailable, reused
	if s.own.Records == nil || unavailable {
		out.MCPCounted = false
	}
	return *out
}

// isSelf 这个身份是不是 AtlHyper 自己
func isSelf(self model.ServiceIdentity, service, namespace, env string) bool {
	return self.Name != "" && self == model.ServiceIdentity{Name: service, Namespace: namespace, Environment: env}
}

// includesSelf 筛选条件里含不含 AtlHyper 自己（与 matchesFilter 同一种比法）
func includesSelf(self model.ServiceIdentity, f model.GenAIUsesFilter) bool {
	return self.Name != "" && (f.Service == "" || f.Service == self.Name) && (f.Namespace == "" || f.Namespace == self.Namespace) &&
		(f.Env == nil || *f.Env == self.Environment)
}

// includesMCP 经 MCP 的调用算不算：筛选含 AtlHyper 自己、没筛模型（它们不经 AtlHyper 的模型）
func includesMCP(self model.ServiceIdentity, f model.GenAIUsesFilter) bool {
	return includesSelf(self, f) && f.Model == ""
}

// seenSelf 链路里见没见过 AtlHyper 自己调大模型（这段时间，或最近 7 天）
func seenSelf(self model.ServiceIdentity, calls *apm.GenAICallList, daily []apm.GenAIDailyUsage) bool {
	return slices.ContainsFunc(daily, func(d apm.GenAIDailyUsage) bool { return isSelf(self, d.Service, d.Namespace, d.Environment) }) ||
		calls != nil && slices.ContainsFunc(calls.Calls, func(c apm.GenAICallRow) bool { return isSelf(self, c.Service, c.Namespace, c.Environment) })
}

// timed 同样耗时的几次
type timed struct {
	ms    float64
	count int
}

// toolAgg 一个工具合起来的数
type toolAgg struct {
	item      model.GenAIToolItem
	durations []timed
	errors    map[string]int
	uses      map[string]*model.GenAIToolUseCount
	chars     int64
	sized     int
	traced    int // 调查里（链路里）调的次数
}

func (a *toolAgg) use(u model.GenAIUse, calls int) {
	key := useGroupKey(u)
	if a.uses[key] == nil {
		a.uses[key] = &model.GenAIToolUseCount{Use: u}
	}
	a.uses[key].Calls += calls
}

// BuildTools 每个工具在这段时间里用得怎样。list 是汇总用的那一份调用（按 filter 筛）；selfSeen 链路里见过 AtlHyper 自己；
// own 是 AtlHyper 现在的工具清单（筛选含它自己时，没被用过的也列）；mcp 经 MCP 的调用
func BuildTools(list *apm.GenAICallList, selfSeen bool, filter model.GenAIUsesFilter, self model.ServiceIdentity, own []model.GenAIOwnTool, mcp []model.GenAIMCPCall) *model.GenAITools {
	out := &model.GenAITools{Items: []model.GenAIToolItem{}, Unused: []model.GenAIToolItem{}, Traces: model.GenAIToolTracesOK, MCPCounted: includesMCP(self, filter)}
	ownByName := map[string]model.GenAIOwnTool{}
	for _, t := range own {
		ownByName[t.Name] = t
	}
	aggs := map[string]*toolAgg{}
	of := func(id model.ServiceIdentity, name string) *toolAgg {
		key := apm.ServiceNodeID(id.Namespace, id.Name, id.Environment) + "|" + name
		if a := aggs[key]; a != nil {
			return a
		}
		a := &toolAgg{item: model.GenAIToolItem{Name: name, Service: id.Name, Namespace: id.Namespace, Environment: id.Environment, Kind: model.GenAIToolOther},
			errors: map[string]int{}, uses: map[string]*model.GenAIToolUseCount{}}
		if t, ok := ownByName[name]; ok && isSelf(self, id.Name, id.Namespace, id.Environment) {
			a.item.Kind, a.item.MCP = model.GenAIToolCurrent, t.MCP
			if t.Report {
				a.item.Kind = model.GenAIToolReport
			}
		}
		aggs[key] = a
		return a
	}

	runs, tooled := map[string]int{}, map[string]bool{} // 每种用途这段时间几次；调过工具的用途
	serviceOf := map[string]model.ServiceIdentity{}
	if list != nil {
		for _, c := range list.Calls {
			if !matchesFilter(c, filter) {
				continue
			}
			if c.ToolUses == nil && c.Tools > 0 {
				out.Traces = model.GenAIToolTracesOutdated
			}
			u := rowUse(c)
			key := useGroupKey(u)
			id := model.ServiceIdentity{Name: c.Service, Namespace: c.Namespace, Environment: c.Environment}
			runs[key]++
			serviceOf[key] = id
			tooled[key] = tooled[key] || c.Tools > 0
			for _, t := range c.ToolUses {
				a := of(id, t.Name)
				n := len(t.DurationsMs)
				a.item.Calls += n
				a.traced += n
				a.item.UsedIn++
				a.use(u, n)
				a.chars, a.sized = a.chars+t.ResultChars, a.sized+t.Sized
				for _, ms := range t.DurationsMs {
					a.durations = append(a.durations, timed{ms, 1})
				}
				for code, k := range t.Errors {
					a.errors[toolErrorCode(code)] += k
				}
			}
		}
	}
	if includesSelf(self, filter) {
		for _, t := range own {
			if !t.Report { // 交报告用的只列用到了的：它们不参与工具的增减
				of(self, t.Name)
			}
		}
		if !selfSeen {
			out.Traces = model.GenAIToolTracesNone
		}
	}
	if out.MCPCounted {
		for _, m := range mcp {
			a := of(self, m.Tool)
			a.item.Calls += m.Count
			a.use(model.GenAIUse{Service: self.Name, Namespace: self.Namespace, Environment: self.Environment, Key: model.GenAIToolMCPUse}, m.Count)
			a.chars, a.sized = a.chars+m.ResultChars, a.sized+m.Sized
			a.durations = append(a.durations, timed{float64(m.DurationMs), m.Count})
			if m.ErrorType != "" {
				a.errors[m.ErrorType] += m.Count
			}
		}
	}

	// 每次调查：这个服务会调工具的那几种用途（这段时间调过工具的）一共几次；摘要这类从不调工具的不算
	investigations := map[model.ServiceIdentity]int{}
	for key, n := range runs {
		if tooled[key] {
			investigations[serviceOf[key]] += n
		}
	}
	for _, a := range aggs {
		out.Items = append(out.Items, a.finish(investigations[model.ServiceIdentity{Name: a.item.Service, Namespace: a.item.Namespace, Environment: a.item.Environment}]))
	}
	slices.SortFunc(out.Items, func(a, b model.GenAIToolItem) int {
		return cmp.Or(cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Service+"/"+a.Namespace+"/"+a.Environment, b.Service+"/"+b.Namespace+"/"+b.Environment))
	})
	if i := slices.IndexFunc(out.Items, func(it model.GenAIToolItem) bool { return it.Calls == 0 }); i >= 0 {
		out.Items, out.Unused = out.Items[:i], append(out.Unused, out.Items[i:]...)
	}
	return out
}

// finish 合起来的数 → 表里的一行；没有的几样为 null，不写成 0
func (a *toolAgg) finish(investigations int) model.GenAIToolItem {
	it := a.item
	it.Errors, it.Uses = []model.GenAIToolErrorCount{}, []model.GenAIToolUseCount{}
	for code, n := range a.errors {
		it.Errors = append(it.Errors, model.GenAIToolErrorCount{Code: code, Count: n, Returned: apm.IsToolReturned(code)})
		it.ErrorCount += n
	}
	slices.SortFunc(it.Errors, func(x, y model.GenAIToolErrorCount) int {
		return cmp.Or(cmp.Compare(y.Count, x.Count), cmp.Compare(x.Code, y.Code))
	})
	for _, u := range a.uses {
		it.Uses = append(it.Uses, *u)
	}
	slices.SortFunc(it.Uses, func(x, y model.GenAIToolUseCount) int {
		return cmp.Or(cmp.Compare(y.Calls, x.Calls), cmp.Compare(x.Use.Key, y.Use.Key))
	})
	it.P50Ms, it.P95Ms = timedPercentile(a.durations, 0.5), timedPercentile(a.durations, 0.95)
	if a.sized > 0 {
		avg := int64(math.Round(float64(a.chars) / float64(a.sized)))
		it.AvgResultChars = &avg
	}
	if investigations > 0 {
		it.Investigations = investigations
		per := round1(float64(a.traced) / float64(investigations))
		it.PerInvestigation = &per
	}
	return it
}

// timedPercentile 最近秩法（与 percentile 同一算法），按次数加权；一次也没有时为 nil
func timedPercentile(list []timed, p float64) *float64 {
	total := 0
	for _, t := range list {
		total += t.count
	}
	if total == 0 {
		return nil
	}
	sorted := slices.Clone(list)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ms < sorted[j].ms })
	rank := max(int(math.Ceil(p*float64(total))), 1)
	for _, t := range sorted {
		if rank -= t.count; rank <= 0 {
			ms := math.Round(t.ms*10) / 10
			return &ms
		}
	}
	return nil
}

// toolErrorCode 链路的 error.type：没有更具体类别的归成「工具出错」，其余原样（页面按它出文字）
func toolErrorCode(errorType string) string {
	if errorType == apm.ErrorTypeOther {
		return apm.ToolErrorOther
	}
	return errorType
}
