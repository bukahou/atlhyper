package genai

import (
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

const (
	// fineUpTo 时间范围不超过它时按 fineBucket 分桶（按小时只有两三根柱子）
	fineUpTo   = 3 * time.Hour
	fineBucket = 5 * time.Minute
	// hourlyUpTo 时间范围不超过它时按小时分桶，否则按天
	hourlyUpTo = 48 * time.Hour
	// dailyDays 「最近几天每天的 token」看几天
	dailyDays = 7
	// maxDailySeries 每天的图最多分几种用途，其余合成一种（Key 为 otherUseKey）
	maxDailySeries = 8
	otherUseKey    = "_other"
	// maxUseItems 「按用途」表最多几行
	maxUseItems = 50
)

// useOf 一次调用属于哪种用途（同名服务两个环境是两种）
func useOf(service, namespace, env, agent, entry string) model.GenAIUse {
	u := model.GenAIUse{Service: service, Namespace: namespace, Environment: env, Agent: agent, Key: agent}
	if agent == "" {
		u.Entry, u.Key = entry, entry
	}
	return u
}

func rowUse(r apm.GenAICallRow) model.GenAIUse {
	return useOf(r.Service, r.Namespace, r.Environment, r.Agent, r.EntrySpan)
}

// useGroupKey 按用途汇总时的分组键：服务身份（命名空间，服务名，环境）+ 用途键
func useGroupKey(u model.GenAIUse) string {
	return apm.ServiceNodeID(u.Namespace, u.Service, u.Environment) + "|" + u.Key
}

func tokenSum(t apm.GenAITokens) model.GenAITokenSum {
	return model.GenAITokenSum{Input: t.Input, CacheRead: t.CacheRead, CacheCreation: t.CacheCreation, Output: t.Output, Reasoning: t.Reasoning, Total: t.Total()}
}

func addTokens(a *model.GenAITokenSum, t apm.GenAITokens) {
	a.Input += t.Input
	a.CacheRead += t.CacheRead
	a.CacheCreation += t.CacheCreation
	a.Output += t.Output
	a.Reasoning += t.Reasoning
	a.Total += t.Total()
}

// bucketSize 时间范围不超过 3 小时按 5 分钟，不超过 48 小时按小时，否则按天
func bucketSize(from, to time.Time) time.Duration {
	if to.Sub(from) <= fineUpTo {
		return fineBucket
	}
	if to.Sub(from) <= hourlyUpTo {
		return time.Hour
	}
	return 24 * time.Hour
}

// BuildUses 组装「AI 应用」页：汇总、每个时间桶的 token、最近 7 天每天的 token（按 loc 的日历）、按用途、出错原因
func BuildUses(list *apm.GenAICallList, daily []apm.GenAIDailyUsage, from, to time.Time, filter model.GenAIUsesFilter, loc *time.Location) model.GenAIUses {
	out := buildUses(list, daily, from, to, filter, loc)
	out.Insight = usesInsight(&out, lastCallOf(filterDaily(daily, filter)))
	return out
}

func buildUses(list *apm.GenAICallList, daily []apm.GenAIDailyUsage, from, to time.Time, filter model.GenAIUsesFilter, loc *time.Location) model.GenAIUses {
	from, to = from.UTC(), to.UTC()
	size := bucketSize(from, to)
	start := from.Truncate(size)
	n := int(math.Ceil(float64(to.Sub(start)) / float64(size)))
	if n < 1 {
		n = 1
	}
	out := model.GenAIUses{
		From: from.Format(time.RFC3339), To: to.Format(time.RFC3339), BucketSeconds: int(size.Seconds()),
		Buckets: make([]model.GenAIBucket, n), Items: []model.GenAIUseItem{}, ErrorReasons: []model.GenAIReasonCount{},
		Daily:    buildDaily(filterDaily(daily, filter), to, loc),
		Services: []model.GenAIFilterOption{}, Models: []model.GenAIFilterOption{},
		// 判没接入看整个集群（不受筛选影响）：这段时间有调用，或最近 7 天每天的用量里有
		Instrumented: len(daily) > 0 || (list != nil && len(list.Calls) > 0),
	}
	if !out.Instrumented {
		out.Reason = model.GenAINoSpans
	}
	for i := range out.Buckets {
		out.Buckets[i].At = start.Add(time.Duration(i) * size).Format(time.RFC3339)
	}
	if list == nil {
		return out
	}
	out.Truncated = list.Truncated
	out.Services, out.Models = filterOptions(list.Calls, filter)

	type useAgg struct {
		item      model.GenAIUseItem
		models    map[string]bool
		durations []float64
		rounds    int
		tokens    int64
		failed    int
		reasons   map[string]int
		lastAt    time.Time
	}
	uses := map[string]*useAgg{}
	services := map[string]bool{}
	reasons := map[string]int{}
	var durations []float64
	inBucket := make([][]float64, n)
	for _, c := range list.Calls {
		if !matchesFilter(c, filter) {
			continue
		}
		durations = append(durations, c.DurationMs)
		out.Summary.Calls++
		addTokens(&out.Summary.Tokens, c.Tokens)
		services[apm.ServiceNodeID(c.Namespace, c.Service, c.Environment)] = true
		if i := int(c.StartedAt.UTC().Sub(start) / size); i >= 0 && i < n {
			b := &out.Buckets[i]
			b.CacheRead += c.Tokens.CacheRead
			b.InputNew += c.Tokens.Input - c.Tokens.CacheRead
			b.Output += c.Tokens.Output
			b.Calls++
			if c.Failed {
				b.Failed++
			}
			inBucket[i] = append(inBucket[i], c.DurationMs)
		}
		if c.Failed {
			out.Summary.Errors++
		}
		if h := out.Summary.Heaviest; h == nil || c.Tokens.Total() > h.Tokens {
			out.Summary.Heaviest = &model.GenAIHeaviest{Use: rowUse(c), Tokens: c.Tokens.Total(), TraceID: c.TraceID, SpanID: c.SpanID}
		}

		u := rowUse(c)
		key := useGroupKey(u)
		agg := uses[key]
		if agg == nil {
			agg = &useAgg{item: model.GenAIUseItem{Use: u, CallsSeries: make([]int, n)}, models: map[string]bool{}, reasons: map[string]int{}}
			uses[key] = agg
		}
		agg.item.Calls++
		agg.rounds += c.Rounds
		agg.tokens += c.Tokens.Total()
		agg.durations = append(agg.durations, c.DurationMs)
		for _, m := range c.Models {
			agg.models[m] = true
		}
		if i := int(c.StartedAt.UTC().Sub(start) / size); i >= 0 && i < n {
			agg.item.CallsSeries[i]++
		}
		if c.Failed {
			agg.failed++
		}
		agg.item.ToolReturned += c.ToolReturned
		agg.item.ToolErrors += c.ToolErrors
		for _, r := range callReasons(c.Failed, c.ErrorTypes, c.FinishReasons) {
			agg.reasons[r]++
			reasons[r]++
		}
		if c.StartedAt.After(agg.lastAt) {
			agg.lastAt = c.StartedAt
			agg.item.Last = model.GenAICallRef{TraceID: c.TraceID, SpanID: c.SpanID, Service: c.Service}
		}
	}
	out.Summary.Services, out.Summary.Uses = len(services), len(uses)
	out.Summary.P50Ms, out.Summary.P95Ms = durationAt(durations, 0.5), durationAt(durations, 0.95)
	for i := range inBucket {
		out.Buckets[i].P95Ms = durationAt(inBucket[i], 0.95)
	}
	out.ErrorReasons = countReasons(reasons)

	for _, agg := range uses {
		it := agg.item
		it.Models = sortedKeys(agg.models)
		it.RoundsAvg = round1(float64(agg.rounds) / float64(it.Calls))
		it.TokensPerCall = agg.tokens / int64(it.Calls)
		it.P95Ms = math.Round(percentile(agg.durations, 0.95))
		it.ErrorPct = round1(float64(agg.failed) / float64(it.Calls) * 100)
		it.Reasons = countReasons(agg.reasons)
		out.Items = append(out.Items, it)
	}
	// 有没做完的在前，其余用得多的在前
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if (a.ErrorPct > 0) != (b.ErrorPct > 0) {
			return a.ErrorPct > 0
		}
		if a.Calls != b.Calls {
			return a.Calls > b.Calls
		}
		return a.Use.Service+a.Use.Key < b.Use.Service+b.Use.Key
	})
	if len(out.Items) > maxUseItems {
		out.Items = out.Items[:maxUseItems]
	}
	return out
}

// buildDaily 到 to 那天为止最近 dailyDays 天（按 loc 的日历；行里的 Day 是 Agent 按同一时区切出的日期），每种用途一串；
// 用途按总量排，超过 maxDailySeries 的合成一种
func buildDaily(rows []apm.GenAIDailyUsage, to time.Time, loc *time.Location) model.GenAIDaily {
	last := startOfDay(to, loc)
	out := model.GenAIDaily{Days: make([]string, dailyDays), TZ: loc.String(), Series: []model.GenAIDailySeries{}}
	index := map[string]int{}
	for i := 0; i < dailyDays; i++ {
		day := last.AddDate(0, 0, i-dailyDays+1).Format("2006-01-02")
		out.Days[i] = day
		index[day] = i
	}
	type series struct {
		use    model.GenAIUse
		tokens []int64
		total  int64
	}
	byUse := map[string]*series{}
	for _, r := range rows {
		i, ok := index[r.Day.UTC().Format("2006-01-02")]
		if !ok {
			continue
		}
		u := useOf(r.Service, r.Namespace, r.Environment, r.Agent, r.EntrySpan)
		key := useGroupKey(u)
		s := byUse[key]
		if s == nil {
			s = &series{use: u, tokens: make([]int64, dailyDays)}
			byUse[key] = s
		}
		s.tokens[i] += r.Tokens
		s.total += r.Tokens
	}
	all := make([]*series, 0, len(byUse))
	for _, s := range byUse {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].total != all[j].total {
			return all[i].total > all[j].total
		}
		return all[i].use.Service+all[i].use.Key < all[j].use.Service+all[j].use.Key
	})
	var other *model.GenAIDailySeries
	for i, s := range all {
		if i < maxDailySeries {
			out.Series = append(out.Series, model.GenAIDailySeries{Use: s.use, Tokens: s.tokens})
			continue
		}
		if other == nil {
			other = &model.GenAIDailySeries{Use: model.GenAIUse{Key: otherUseKey}, Tokens: make([]int64, dailyDays)}
		}
		for d, v := range s.tokens {
			other.Tokens[d] += v
		}
	}
	if other != nil {
		out.Series = append(out.Series, *other)
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// percentile 最近秩法（p 取 0–1）；空切片为 0
func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	s := append([]float64(nil), values...)
	sort.Float64s(s)
	i := int(math.Ceil(p*float64(len(s)))) - 1
	if i < 0 {
		i = 0
	}
	return s[i]
}

// median 中间值（偶数个取两中之均）
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	s := append([]float64(nil), values...)
	sort.Float64s(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func matchesFilter(c apm.GenAICallRow, f model.GenAIUsesFilter) bool {
	return (f.Namespace == "" || c.Namespace == f.Namespace) && (f.Service == "" || c.Service == f.Service) &&
		(f.Env == nil || c.Environment == *f.Env) && (f.Model == "" || slices.Contains(c.Models, f.Model))
}

func filterDaily(daily []apm.GenAIDailyUsage, f model.GenAIUsesFilter) []apm.GenAIDailyUsage {
	if f.Namespace == "" && f.Service == "" && f.Env == nil {
		return daily
	}
	out := make([]apm.GenAIDailyUsage, 0, len(daily))
	for _, d := range daily {
		if (f.Namespace == "" || d.Namespace == f.Namespace) && (f.Service == "" || d.Service == f.Service) && (f.Env == nil || d.Environment == *f.Env) {
			out = append(out, d)
		}
	}
	return out
}

// filterOptions 筛选下拉：调过的服务（按命名空间 + 服务 + 环境分）与用到的模型，次数多的在前（同次数按名字、命名空间、环境）；
// 服务那一组带上同名时靠什么分开；当前筛的服务这段时间没调用时也列在最后（0 次），并标出当前筛的那一项
func filterOptions(calls []apm.GenAICallRow, f model.GenAIUsesFilter) (services, models []model.GenAIFilterOption) {
	services, models = countFilterOptions(calls)
	if f.Service != "" && !slices.ContainsFunc(services, func(o model.GenAIFilterOption) bool { return serviceOptionMatches(o, f) }) {
		opt := model.GenAIFilterOption{Name: f.Service, Namespace: f.Namespace}
		if f.Env != nil {
			opt.Environment = *f.Env
		}
		services = append(services, opt)
	}
	ids := make([]model.ServiceIdentity, len(services))
	for i, o := range services {
		ids[i] = model.ServiceIdentity{Name: o.Name, Namespace: o.Namespace, Environment: o.Environment}
	}
	for i, d := range model.DistinguishSameNames(ids) {
		services[i].DistinguishBy = d
	}
	if f.Service != "" {
		if i := slices.IndexFunc(services, func(o model.GenAIFilterOption) bool { return serviceOptionMatches(o, f) }); i >= 0 {
			services[i].Selected = true
		}
	}
	for i := range models {
		models[i].Selected = f.Model != "" && models[i].Name == f.Model
	}
	return services, models
}

// serviceOptionMatches 下拉的一项是不是当前筛的服务（与 matchesFilter 同一种比法：筛选没带命名空间、环境时不比）
func serviceOptionMatches(o model.GenAIFilterOption, f model.GenAIUsesFilter) bool {
	return (f.Namespace == "" || o.Namespace == f.Namespace) && o.Name == f.Service && (f.Env == nil || o.Environment == *f.Env)
}

// countFilterOptions 调过的服务与用到的模型各几次，次数多的在前
func countFilterOptions(calls []apm.GenAICallRow) (services, models []model.GenAIFilterOption) {
	bySvc, byModel := map[model.GenAIFilterOption]int{}, map[model.GenAIFilterOption]int{}
	for _, c := range calls {
		bySvc[model.GenAIFilterOption{Name: c.Service, Namespace: c.Namespace, Environment: c.Environment}]++
		for _, m := range c.Models {
			byModel[model.GenAIFilterOption{Name: m}]++
		}
	}
	toList := func(m map[model.GenAIFilterOption]int) []model.GenAIFilterOption {
		out := make([]model.GenAIFilterOption, 0, len(m))
		for opt, n := range m {
			opt.Calls = n
			out = append(out, opt)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Calls != out[j].Calls {
				return out[i].Calls > out[j].Calls
			}
			if out[i].Name != out[j].Name {
				return out[i].Name < out[j].Name
			}
			if out[i].Namespace != out[j].Namespace {
				return out[i].Namespace < out[j].Namespace
			}
			return out[i].Environment < out[j].Environment
		})
		return out
	}
	return toList(bySvc), toList(byModel)
}

// lastCallOf 最近 7 天里最后一次调用是哪一次；没有、或旧版 Station 没有给出时为 nil
func lastCallOf(daily []apm.GenAIDailyUsage) *apm.GenAIDailyUsage {
	var last *apm.GenAIDailyUsage
	for i := range daily {
		if d := &daily[i]; d.Last != nil && (last == nil || d.Last.At.After(last.Last.At)) {
			last = d
		}
	}
	return last
}

// durationAt 几次调用花多久的分位数（毫秒，取整）；一次都没有时为 nil
func durationAt(durations []float64, q float64) *float64 {
	if len(durations) == 0 {
		return nil
	}
	v := math.Round(percentile(durations, q))
	return &v
}

func viewCall(service, traceID, spanID string) model.InsightAction {
	return model.InsightAction{Code: insight.ActionViewAICall, Target: model.InsightTarget{Kind: "ai_call", Ref: service + "/" + traceID + "/" + spanID}}
}

// usesInsight 顶上那句：没有调用（最近一次是什么时候）/ 有几次没做完、多半为什么 / 都做完了；补充句：只统计了一部分。
// 用了多少、多慢不在这里说，下面的图上写着
func usesInsight(u *model.GenAIUses, last *apm.GenAIDailyUsage) model.Insight {
	out := model.Insight{Scope: insight.ScopeAIApps, Tone: model.ToneOK, Detail: []model.Phrase{}, Actions: []model.InsightAction{}}
	s := u.Summary
	switch {
	case !u.Instrumented:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(insight.CodeAIAppsNotInstrumented, nil)
	case s.Calls == 0:
		out.Tone = model.ToneUnknown
		out.Headline = model.NewPhrase(insight.CodeAIAppsNone, nil)
		if last != nil {
			use := useOf(last.Service, last.Namespace, last.Environment, last.Agent, last.EntrySpan)
			out.Detail = append(out.Detail, model.NewPhrase(insight.CodeAIAppsLast, map[string]any{"at": last.Last.At.UTC().Format(time.RFC3339), "service": use.Service, "useKey": use.Key}))
			out.Actions = append(out.Actions, viewCall(use.Service, last.Last.TraceID, last.Last.SpanID))
		}
	case s.Errors > 0 && len(u.ErrorReasons) > 0:
		out.Tone = model.ToneWarn
		out.Headline = model.NewPhrase(insight.CodeAIAppsErrors, map[string]any{"calls": s.Calls, "count": s.Errors, "reasonCode": u.ErrorReasons[0].Code})
	default:
		out.Headline = model.NewPhrase(insight.CodeAIAppsOK, map[string]any{"calls": s.Calls})
	}
	if u.Truncated && s.Calls > 0 {
		out.Detail = append(out.Detail, model.NewPhrase(insight.CodeAIAppsTruncated, map[string]any{"calls": s.Calls}))
	}
	return out
}
