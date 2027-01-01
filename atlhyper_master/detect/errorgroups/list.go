// list.go 错误列表：这段时间里的各种错误，连同汇总与各筛选项的个数。

package errorgroups

import (
	"cmp"
	"context"
	"slices"
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/testtools"
)

// List 这段时间的各种错误
func (s *Service) List(ctx context.Context, q ListQuery) (*model.ErrorGroupList, error) {
	rules := rulesFor(q.From, q.To)
	params := allGroupsParams(q.From, q.To, rules)
	var all func() (*apm.ErrorGroupsResult, error) // 按服务筛时「服务」下拉要的不筛的那份
	if q.Service != "" {
		all = s.query.errorGroupsLater(ctx, q.ClusterID, params, pageCacheTTL)
	}
	params.Service = q.Service
	res, err := s.query.errorGroups(ctx, q.ClusterID, params, pageCacheTTL)
	if err != nil {
		return nil, err
	}
	stored, err := s.loadStored(ctx, q.ClusterID)
	if err != nil {
		return nil, err
	}
	baseline := map[apm.ErrorGroupKey]int64{}
	for _, b := range res.Baseline {
		baseline[b.ErrorGroupKey] = b.Count
	}
	requests := requestsOf(res)
	out := &model.ErrorGroupList{
		From: stamp(res.From), To: stamp(res.To), Window: model.WindowBetween(q.From, q.To), StepSeconds: res.StepSeconds, Rules: rules,
		Items: []model.ErrorGroupItem{}, Truncated: res.Truncated, ContentHidden: !q.CanReadContent,
	}
	envKinds := map[string]int{}
	groups := visibleGroups(res.Groups, q.Hidden)
	buckets := 0
	if len(groups) > 0 {
		buckets = len(groups[0].Buckets)
	}
	out.PerStep = model.ErrorStepCounts{Fresh: make([]int64, buckets), Old: make([]int64, buckets)}

	byService := map[[2]string]int64{}
	var errTraces, requestTotal int64
	seenService := map[[3]string]bool{}
	var related map[string][]model.ErrorRelation
	if q.CanReadContent {
		related = relatedOf(groups)
	}
	for i := range groups {
		g := &groups[i]
		if q.Service != "" && q.Namespace != nil && *q.Namespace != g.Namespace {
			continue // 按（命名空间，服务名）筛：与服务名的筛选一样在一切计数之前
		}
		it := s.item(itemInput{stat: g, fp: Fingerprint(g.ErrorGroupKey), baseline: baseline[g.ErrorGroupKey], requests: requests.of(g.ErrorGroupKey, false), from: res.From, to: res.To},
			stored, rules, q.CanReadContent)
		it.Related = relatedFor(related, it.Fingerprint)
		if q.Class == "" || q.Class == it.Class {
			envKinds[it.Environment]++ // 环境筛选的选项：按类别筛、不按环境筛
		}
		if !(apm.ServiceScope{Env: q.Env, EnvGroup: q.EnvGroup}).Matches(it.Namespace, it.Environment) {
			continue // 概况的每一项（两类各几种、调用方变多、汇总、按服务计数、每格次数）都只算这个环境
		}
		countClass(&out.Summary.ByClass, it)
		if it.Class == model.ErrorClassClient && it.State == model.ErrorStateRising {
			if out.ClientRising == nil {
				out.ClientRising = &model.ErrorClientRising{}
			}
			out.ClientRising.Kinds++
			out.ClientRising.Occurrences += it.Count
		}
		if q.Class != "" && q.Class != it.Class {
			continue // 汇总、按服务计数、每格次数都只算这一类（两类各几种不随类别筛选变）
		}
		countState(&out.Summary.ByState, it.State)
		out.Summary.Kinds++
		out.Summary.Occurrences += it.Count
		byService[[2]string{it.Namespace, it.Service}] += it.Count
		errTraces += it.Affected.Count
		if svc := [3]string{it.Namespace, it.Service, it.Environment}; !seenService[svc] {
			seenService[svc] = true
			requestTotal += requests.of(g.ErrorGroupKey, false)
		}
		target := out.PerStep.Old
		if markedFresh(it) {
			target = out.PerStep.Fresh
		}
		for b, n := range it.Series {
			if b < len(target) {
				target[b] += n
			}
		}
		if q.State == "" || q.State == it.State {
			out.Items = append(out.Items, it)
		}
	}
	out.Summary.ErrorRequestPct = pct(errTraces, requestTotal)
	out.Environments = envFacets(envKinds)
	var topKey [2]string
	for svc, n := range byService {
		if n > out.Summary.TopServiceCount || (n == out.Summary.TopServiceCount && (svc[1] < topKey[1] || (svc[1] == topKey[1] && svc[0] < topKey[0]))) {
			topKey, out.Summary.TopServiceCount = svc, n
		}
	}
	out.Summary.TopService = topKey[1]
	out.Summary.TopServicePct = pct(out.Summary.TopServiceCount, out.Summary.Occurrences)
	sortItems(out.Items, q.FreshFirst)
	out.Services = serviceOptions(q, all, byService)
	return out, nil
}

// sortItems 两类都列，服务端的排前面：调用方的问题次数常常多得多，混排会把真故障压在下面。
// 同类里按次数从多到少；freshFirst 时先看是不是新出现、又出现、变多的
func sortItems(items []model.ErrorGroupItem, freshFirst bool) {
	class := func(it model.ErrorGroupItem) int {
		if it.Class == model.ErrorClassServer {
			return 0
		}
		return 1
	}
	state := func(it model.ErrorGroupItem) int {
		if at := slices.Index(freshStates, it.State); freshFirst && at >= 0 {
			return at
		}
		return len(freshStates)
	}
	slices.SortStableFunc(items, func(a, b model.ErrorGroupItem) int {
		return cmp.Or(cmp.Compare(class(a), class(b)), cmp.Compare(state(a), state(b)), cmp.Compare(b.Count, a.Count))
	})
}

// freshStates 要先看的几种状态，按先后
var freshStates = []string{model.ErrorStateNew, model.ErrorStateBack, model.ErrorStateRising}

// visibleGroups 去掉测试工具名单命名空间里的错误（名单为空时原样）
func visibleGroups(groups []apm.ErrorGroupStat, hidden testtools.List) []apm.ErrorGroupStat {
	if hidden.IsEmpty() {
		return groups
	}
	out := make([]apm.ErrorGroupStat, 0, len(groups))
	for _, g := range groups {
		if !hidden.HasNamespace(g.Namespace) {
			out = append(out, g)
		}
	}
	return out
}

// serviceOptions 「服务」下拉，按（命名空间，服务名）一项：没按服务筛时就是这次的计数；按服务筛时另取不筛的那份
// （与列表页同一个查询、同一份缓存），取不到时只列当前这个服务（不让整页失败）。选中的那一项由这里标出：
// 带命名空间时是那一项；只带服务名时这个名字只有一个命名空间就是它，否则（或这段时间没出错）另加一项不分命名空间的
func serviceOptions(q ListQuery, unfiltered func() (*apm.ErrorGroupsResult, error), byService map[[2]string]int64) []model.ErrorServiceCount {
	if q.Service != "" {
		all, err := unfiltered()
		if err != nil {
			log.Warn("取「服务」下拉失败，只列当前服务", "cluster", q.ClusterID, "err", err)
		} else {
			byService = map[[2]string]int64{}
			for _, g := range visibleGroups(all.Groups, q.Hidden) {
				byService[[2]string{g.Namespace, g.Service}] += g.Count
			}
		}
	}
	out := make([]model.ErrorServiceCount, 0, len(byService)+1)
	for k, n := range byService {
		out = append(out, model.ErrorServiceCount{Namespace: k[0], Name: k[1], Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Namespace < out[j].Namespace
	})
	ids := make([]model.ServiceIdentity, len(out))
	for i, o := range out {
		ids[i] = model.ServiceIdentity{Name: o.Name, Namespace: o.Namespace}
	}
	for i, by := range model.DistinguishSameNames(ids) {
		if by != model.DistinguishNone {
			out[i].DistinguishBy = model.DistinguishNamespace // 下拉不分环境：同名的只会在命名空间上不同
		}
	}
	if q.Service == "" {
		return out
	}
	var hits []int
	var sum int64
	for i, o := range out {
		if o.Name == q.Service && (q.Namespace == nil || *q.Namespace == o.Namespace) {
			hits = append(hits, i)
			sum += o.Count
		}
	}
	if len(hits) == 1 {
		out[hits[0]].Selected = true
		return out
	}
	opt := model.ErrorServiceCount{Name: q.Service, Count: sum, Selected: true, AnyNamespace: q.Namespace == nil}
	if q.Namespace != nil {
		opt.Namespace = *q.Namespace
	}
	return append(out, opt)
}

func countClass(c *model.ErrorClassCounts, it model.ErrorGroupItem) {
	target := &c.Server
	if it.Class == model.ErrorClassClient {
		target = &c.Client
	}
	target.Kinds++
	target.Occurrences += it.Count
	countState(&target.ByState, it.State)
}

func countState(c *model.ErrorStateCounts, state string) {
	switch state {
	case model.ErrorStateNew:
		c.New++
	case model.ErrorStateBack:
		c.Back++
	case model.ErrorStateRising:
		c.Rising++
	case model.ErrorStateKnown:
		c.Known++
	default:
		c.Ongoing++
	}
}

// envFacets 环境筛选的选项：种数多的在前，同数按名字（空串 = 未标环境，排在同数的最前）
func envFacets(kinds map[string]int) []model.EnvironmentFacet {
	out := make([]model.EnvironmentFacet, 0, len(kinds))
	for env, n := range kinds {
		out = append(out, model.EnvironmentFacet{Name: env, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}
