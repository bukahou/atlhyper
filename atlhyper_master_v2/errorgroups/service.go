package errorgroups

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/testtools"
)

var log = logger.Module("ErrorGroups")

// 每次最多算几种（按次数从多到少）、库里一个集群最多读几种
const (
	maxListGroups   = 200
	maxStoredGroups = 5000
	detailSamples   = 5
	maxEpisodes     = 10
	maxLogLines     = 20
	// sampleLogWindow 样例请求前后多久的日志
	sampleLogWindow = 15 * time.Minute
)

// Service ErrorGroups 的实现；Start 之后每分钟刷新一次
type Service struct {
	repo      database.ErrorGroupRepository
	query     *agentQuery
	agents    AgentLister
	incidents IncidentReader    // nil = 一回开始时不记事件
	watchers  ConditionWatchers // nil = 不反查盯着这一种的条件开的事件
	snaps     SnapshotReader    // nil = 详情不列被终止的容器
	progress  IncidentProgress  // nil = 详情不带挂着的事件查到哪一步
	now       func() time.Time

	mu        sync.Mutex
	watermark map[string]time.Time  // 各集群已经刷新到的时刻（库里另存一份，重启后从库里接着刷）
	recent    map[string]*recentLog // 各集群最近一小时每次刷新的次数（告警条件数次数用，只在内存里）

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewErrorGroupService 创建错误合并服务
func NewErrorGroupService(repo database.ErrorGroupRepository, cmds CommandRunner, agents AgentLister, incidents IncidentReader, snaps SnapshotReader) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{repo: repo, agents: agents, incidents: incidents, snaps: snaps, now: time.Now, watermark: map[string]time.Time{}, recent: map[string]*recentLog{}, ctx: ctx, cancel: cancel}
	s.query = newAgentQuery(cmds)
	return s
}

func rulesFor(from, to time.Time) model.ErrorGroupRules {
	return model.ErrorGroupRules{
		QuietHours: model.ErrorQuietHours, RisingFactor: model.ErrorRisingFactor, BaselineDays: model.ErrorBaselineDays,
		RisingApplies: to.Sub(from) <= model.ErrorBaselineMaxWindow,
	}
}

func baselineDaysFor(r model.ErrorGroupRules) int {
	if !r.RisingApplies {
		return 0
	}
	return r.BaselineDays
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// storedView 库里的种类与回合概况（按指纹）
type storedView struct {
	groups   map[string]*database.ErrorGroup
	episodes map[string]*database.ErrorEpisodeSummary
	// watching 指纹 → 盯着它的告警条件开的、还没关闭的事件（这一回开始时还没有那起事件时，也能反查到）
	watching map[string]string
}

func (s *Service) loadStored(ctx context.Context, clusterID string) (*storedView, error) {
	groups, err := s.repo.ListGroups(ctx, clusterID, maxStoredGroups)
	if err != nil {
		return nil, fmt.Errorf("读错误种类: %w", err)
	}
	sums, err := s.repo.EpisodeSummaries(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读错误回合: %w", err)
	}
	v := &storedView{groups: map[string]*database.ErrorGroup{}, episodes: map[string]*database.ErrorEpisodeSummary{}}
	for _, g := range groups {
		v.groups[g.Fingerprint] = g
	}
	for _, e := range sums {
		v.episodes[e.Fingerprint] = e
	}
	if s.watchers != nil {
		if v.watching, err = s.watchers.WatchingIncidents(ctx, clusterID); err != nil {
			// 读不到只是少了反查，列表照给（关联的事件仍按这一回开始时记下的）
			log.Warn("读盯着错误的事件失败", "cluster", clusterID, "err", err)
		}
	}
	return v, nil
}

// rowOf 指纹 fp 的这一种在库里记的那一行与各回概况。还没按现在的指纹记进库的，读它以前记的那一行（predecessorsOf 的先后）：
// 分法加命名空间与环境之前的旧指纹那一行；按日志里的异常类型分出来的，再看拆之前那一种（异常类型为空）与它的旧指纹那一行。
// 上线后没再出现的种类，第一次出现、已知、各回与改之前一样
func (v *storedView) rowOf(g *apm.ErrorGroupStat, fp string) (*database.ErrorGroup, *database.ErrorEpisodeSummary) {
	at := v.episodeFingerprint(g, fp)
	st := v.groups[at]
	ep := v.episodes[fp]
	if ep == nil && at != fp {
		ep = v.episodes[at]
	}
	return st, ep
}

// episodeFingerprint 读哪个指纹那一行（各回也记在它下面）：库里有现在的指纹就是它；没有时按 predecessorsOf 找到的第一行。
// 回合不并：已按现在的指纹记进库的只列它自己的
func (v *storedView) episodeFingerprint(g *apm.ErrorGroupStat, fp string) string {
	if _, ok := v.groups[fp]; ok {
		return fp
	}
	for _, p := range predecessorsOf(g) {
		if old, found := v.groups[p.fp]; found && (!p.legacyOnly || isLegacyRow(old)) {
			return p.fp
		}
	}
	return fp
}

// seenRange 第一次 / 最近一次出现：这段时间 Agent 看到的与库里存的（rowOf 那一行），取较早 / 较晚者
func seenRange(g *apm.ErrorGroupStat, fp string, stored *storedView) (first, last time.Time) {
	first, last = g.FirstAt, g.LastAt
	if st, _ := stored.rowOf(g, fp); st != nil {
		if !st.FirstSeen.IsZero() && st.FirstSeen.Before(first) {
			first = st.FirstSeen
		}
		if st.LastSeen.After(last) {
			last = st.LastSeen
		}
	}
	return first, last
}

// codeWindowFor 代码改动查哪段：从 start 起 ErrorCodeWindow，不超过现在；离现在不到 1 分钟时取 1 分钟
// （查代码改动的一方再往前多找发布）。没有开始时间时取到现在为止的 ErrorCodeWindow
func codeWindowFor(start, now time.Time) model.ErrorCodeWindowRange {
	if start.IsZero() {
		start = now.Add(-model.ErrorCodeWindow)
	}
	to := start.Add(model.ErrorCodeWindow)
	latest := now
	if minEnd := start.Add(time.Minute); minEnd.After(latest) {
		latest = minEnd
	}
	if latest.Before(to) {
		to = latest
	}
	return model.ErrorCodeWindowRange{From: stamp(start), To: stamp(to)}
}

// itemInput 一种错误这段时间的数：分组键、指纹（旧指纹那一种是旧指纹）、过去同一时段的次数、所在服务的入口请求数
type itemInput struct {
	stat     *apm.ErrorGroupStat
	fp       string
	baseline int64
	requests int64
}

// item 一种错误这段时间的样子（状态、影响、第一次 / 最近一次取库里的与这段时间的较早 / 较晚者）。
// 盯着它的条件开的事件按指纹找，找不到再按旧指纹（条件是分法改之前建的）
func (s *Service) item(x itemInput, stored *storedView, from time.Time, rules model.ErrorGroupRules, canReadContent bool) model.ErrorGroupItem {
	g, fp := x.stat, x.fp
	first, last := seenRange(g, fp, stored)
	known, incident := false, ""
	in := stateInput{windowFrom: from, count: g.Count, baselineCount: x.baseline, baselineDays: baselineDaysFor(rules)}
	st, ep := stored.rowOf(g, fp)
	if st != nil {
		known = st.KnownBy != ""
	}
	if ep != nil {
		in.episodes, in.latestEpisodeStart = ep.Episodes, ep.LatestStartedAt
		if ep.LatestOpen {
			incident = ep.LatestIncidentID
		}
	}
	if incident == "" {
		incident = stored.watching[fp]
	}
	for _, p := range predecessorsOf(g) {
		if incident != "" {
			break
		}
		incident = stored.watching[p.fp]
	}
	in.firstSeen, in.known = first, known
	it := model.ErrorGroupItem{
		Fingerprint: fp, Service: g.Service, Namespace: g.Namespace, Environment: g.Environment, Type: g.ErrorType, Operation: g.Operation,
		Call: g.Peer != "", Class: ClassOf(g.ErrorGroupKey), StatusCode: g.StatusCode, Method: g.Method,
		Count: g.Count, Series: g.Buckets, FirstSeen: stamp(first), LastSeen: stamp(last),
		State: stateOf(in), Known: known, IncidentID: incident,
		Affected: model.ErrorAffected{Count: g.Traces, Pct: pct(g.Traces, x.requests)},
	}
	if it.Series == nil {
		it.Series = []int64{}
	}
	it.Related = []model.ErrorRelation{}
	// 被调的路径、对端（被调方的主机等）与样例信息是内容级：没有 traces.read 时置空并标明隐去
	it.Operation, it.Peer, it.OperationHidden, it.PeerHidden = model.ErrorCallView(it.Call, canReadContent, g.Operation, g.Peer)
	if canReadContent && len(g.Samples) > 0 {
		it.SampleMessage = g.Samples[0].Message
	}
	return it
}

// pct 百分比，保留一位；分母为 0 时为 0；超过 100 按 100（同一个请求可能出现在几种错误里）
func pct(part, whole int64) float64 {
	if whole <= 0 {
		return 0
	}
	v := float64(part) / float64(whole) * 100
	if v > 100 {
		v = 100
	}
	return float64(int64(v*10+0.5)) / 10
}

// List 这段时间的各种错误
func (s *Service) List(ctx context.Context, q ListQuery) (*model.ErrorGroupList, error) {
	rules := rulesFor(q.From, q.To)
	res, err := s.query.errorGroups(ctx, q.ClusterID, command.QueryTracesParams{
		TimeWindow: windowParams(q.From, q.To), Service: q.Service,
		Series: true, BaselineDays: baselineDaysFor(rules), Samples: 1, Limit: maxListGroups,
	}, pageCacheTTL)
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
		it := s.item(itemInput{stat: g, fp: Fingerprint(g.ErrorGroupKey), baseline: baseline[g.ErrorGroupKey], requests: requests.of(g.ErrorGroupKey, false)},
			stored, res.From, rules, q.CanReadContent)
		it.Related = relatedFor(related, it.Fingerprint)
		if q.Class == "" || q.Class == it.Class {
			envKinds[it.Environment]++ // 环境筛选的选项：按类别筛、不按环境筛
		}
		if q.Env != nil && *q.Env != it.Environment {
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
		if isFresh(it.State) {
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
	// 两类都列，服务端的排前面（同类里按次数从多到少）：调用方的问题次数常常多得多，混排会把真故障压在下面
	sort.SliceStable(out.Items, func(i, j int) bool {
		if si, sj := out.Items[i].Class == model.ErrorClassServer, out.Items[j].Class == model.ErrorClassServer; si != sj {
			return si
		}
		return out.Items[i].Count > out.Items[j].Count
	})
	out.Services = s.serviceOptions(ctx, q, rules, byService)
	return out, nil
}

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
func (s *Service) serviceOptions(ctx context.Context, q ListQuery, rules model.ErrorGroupRules, byService map[[2]string]int64) []model.ErrorServiceCount {
	if q.Service != "" {
		all, err := s.query.errorGroups(ctx, q.ClusterID, command.QueryTracesParams{
			TimeWindow: windowParams(q.From, q.To), Series: true, BaselineDays: baselineDaysFor(rules), Samples: 1, Limit: maxListGroups,
		}, pageCacheTTL)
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

// ClassOf 一种错误的类别（页面与筛选用的叫法）：调用方的问题 / 服务端的
func ClassOf(k apm.ErrorGroupKey) string {
	if k.Class == apm.ErrorClassClient {
		return model.ErrorClassClient
	}
	return model.ErrorClassServer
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

// detailBudget 一次详情最多等多久（可能连查三次 Agent；要短于页面请求的超时）：到期先返回，
// 还在跑的查询照常进缓存，下次打开直接用；样例日志只用剩下的时间，来不及就空着
var detailBudget = 25 * time.Second

// Detail 一种错误：次数与曲线、出错的请求有什么共同点、出错的位置、样例、日志、以前出现过的几回
func (s *Service) Detail(ctx context.Context, q DetailQuery) (*model.ErrorGroupDetail, error) {
	if !model.ValidErrorFingerprint(q.Fingerprint) {
		return nil, model.ErrErrorGroupNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, detailBudget)
	defer cancel()
	ref, err := s.lookupKey(ctx, q.ClusterID, q.Fingerprint, q.From, q.To)
	if err != nil {
		return nil, err
	}
	stored := ref.stored
	rules := rulesFor(q.From, q.To)
	res, err := s.query.errorGroups(ctx, q.ClusterID, ref.groupParams(command.QueryTracesParams{
		TimeWindow: windowParams(q.From, q.To), Series: true, BaselineDays: baselineDaysFor(rules), Samples: detailSamples,
	}), pageCacheTTL)
	if err != nil {
		return nil, err
	}
	view, err := s.loadStored(ctx, q.ClusterID)
	if err != nil {
		return nil, err
	}
	// 这段时间一次都没有时，Agent 不给这一种：用库里的补一个空的（次数 0、曲线全 0）。旧指纹那一种是几种合起来的
	stat, ok := ref.pick(res.Groups)
	if !ok {
		stat = apm.ErrorGroupStat{ErrorGroupKey: ref.key, Samples: []apm.ErrorSample{}}
		stat.Buckets = make([]int64, bucketsBetween(res.From, res.To, res.StepSeconds))
		if stored != nil {
			stat.FirstAt, stat.LastAt = stored.FirstSeen, stored.LastSeen
		}
	}
	if len(stat.Buckets) == 0 {
		stat.Buckets = make([]int64, bucketsBetween(res.From, res.To, res.StepSeconds))
	}
	if len(stat.Samples) > detailSamples {
		stat.Samples = stat.Samples[:detailSamples]
	}
	spread, only := dimensionsOf(res.Dimensions, stat.Count)
	out := &model.ErrorGroupDetail{
		Group: s.item(itemInput{stat: &stat, fp: q.Fingerprint, baseline: ref.baselineOf(res.Baseline), requests: requestsOf(res).of(stat.ErrorGroupKey, ref.legacy)},
			view, res.From, rules, q.CanReadContent),
		SplitInto: []model.ErrorGroupRef{},
		From:      stamp(res.From), To: stamp(res.To), StepSeconds: res.StepSeconds, Rules: rules,
		Kills: []model.ErrorKill{}, Dimensions: spread, DimensionsOnly: only,
		Samples: []model.ErrorSampleView{}, Logs: []model.ErrorLogLine{}, Episodes: []model.ErrorEpisodeView{},
		Locks: model.ErrorDetailLocks{Content: !q.CanReadContent, Logs: !q.CanReadLogs},
	}
	out.SplitInto, out.SplitBy = s.splitInto(ctx, q.ClusterID, ref)
	out.Quiet = out.Group.Count == 0
	out.Regrouped = out.Quiet && Regrouped(stored)
	if q.CanReadContent {
		out.Group.Related = s.relatedInWindow(ctx, q)
	}
	if q.CanReadContent {
		for _, sm := range stat.Samples {
			if out.Stack == nil && sm.Stacktrace != "" {
				if out.Stack = parseStack(sm.Stacktrace); out.Stack != nil {
					out.Stack.Source = sm.Source
				}
			}
			out.Samples = append(out.Samples, model.ErrorSampleView{TraceID: sm.TraceID, SpanID: sm.SpanID, At: stamp(sm.Timestamp), DurationMs: sm.DurationMs, Pod: sm.Pod, Message: sm.Message,
				StatusCode: sm.StatusCode, RootService: sm.RootService, RootOperation: sm.RootOperation, Peer: stat.Peer, ErrorSource: sm.Source})
		}
		if out.Stack == nil {
			out.CodeLocation = codeLocationOf(stat.Samples)
		}
	}
	if q.CanReadLogs && len(stat.Samples) > 0 {
		out.Logs = s.sampleLogs(ctx, q.ClusterID, stat.Samples[0])
	}
	out.Kills = s.killsIn(q.ClusterID, stat.Namespace, stat.Service, res.From, res.To)
	if out.Episodes, err = s.episodesOf(ctx, q.ClusterID, view.episodeFingerprint(&stat, q.Fingerprint)); err != nil {
		return nil, err
	}
	out.Concentration = concentrationOf(res.Dimensions, stat.Count)
	out.Recurrence = recurrenceOf(out.Episodes, q.To, out.Group.FirstSeen)
	out.SampleCommon = sampleCommonOf(out.Samples, stat.Service, stat.Operation)
	out.Incident = s.incidentOf(ctx, q, out)
	// 代码改动从最近一回（各回按开始时间倒序）开始看；没有回合时从第一次出现看
	codeStart, _ := seenRange(&stat, q.Fingerprint, view)
	if len(out.Episodes) > 0 {
		codeStart, _ = time.Parse(time.RFC3339, out.Episodes[0].StartedAt)
	}
	out.CodeWindow = codeWindowFor(codeStart, s.now())
	if out.Group.Environment != "" { // 报了环境的才按环境找仓库；没报环境、旧指纹那一种（几个环境合起来）与以前一样不分环境
		env := out.Group.Environment
		out.CodeWindow.Env = &env
	}
	return out, nil
}

// relatedInWindow 详情这一种在这段时间里上下游的关联：取与列表页同一个查询（同一份缓存）；取不到时只是没有这一块
func (s *Service) relatedInWindow(ctx context.Context, q DetailQuery) []model.ErrorRelation {
	rules := rulesFor(q.From, q.To)
	all, err := s.query.errorGroups(ctx, q.ClusterID, command.QueryTracesParams{
		TimeWindow: windowParams(q.From, q.To), Series: true, BaselineDays: baselineDaysFor(rules), Samples: 1, Limit: maxListGroups,
	}, pageCacheTTL)
	if err != nil {
		log.Warn("取上下游关联失败", "cluster", q.ClusterID, "err", err)
		return []model.ErrorRelation{}
	}
	return relatedFor(relatedOf(all.Groups), q.Fingerprint)
}

func bucketsBetween(from, to time.Time, step int) int {
	if step <= 0 || !from.Before(to) {
		return 0
	}
	w := time.Duration(step) * time.Second
	return int((to.Sub(from) + w - 1) / w)
}

// dimensionsOf 分布 → 占这一种这段时间次数的百分比。一个维度只有一个取值、且次数等于这一种的总次数（全在它上面）时
// 不列比例（永远是 100%，没有信息量），放进 only；其余照列（Agent 每个维度给次数最多的几个取值，只给了一个就是只有一个）
func dimensionsOf(dims []apm.ErrorDimension, total int64) (spread []model.ErrorDimension, only []model.ErrorDimensionValue) {
	values := map[string]int{}
	for _, d := range dims {
		values[d.Field]++
	}
	spread, only = []model.ErrorDimension{}, []model.ErrorDimensionValue{}
	for _, d := range dims {
		if values[d.Field] == 1 && total > 0 && d.Count >= total {
			only = append(only, model.ErrorDimensionValue{Field: d.Field, Value: d.Value})
			continue
		}
		spread = append(spread, model.ErrorDimension{Field: d.Field, Value: d.Value, Count: d.Count, Pct: pct(d.Count, total)})
	}
	return spread, only
}

// sampleLogs 第一条样例请求前后的日志（同一个 TraceId）；查不到只是这一块空着，不让整个详情失败
func (s *Service) sampleLogs(ctx context.Context, clusterID string, sm apm.ErrorSample) []model.ErrorLogLine {
	out := []model.ErrorLogLine{}
	res, err := s.query.logs(ctx, clusterID, command.QueryLogsParams{
		TimeWindow: windowParams(sm.Timestamp.Add(-sampleLogWindow), sm.Timestamp.Add(sampleLogWindow)),
		TraceID:    sm.TraceID, Limit: maxLogLines,
	}, pageCacheTTL)
	if err != nil {
		log.Warn("取样例请求的日志失败", "cluster", clusterID, "err", err)
		return out
	}
	for _, l := range res.Logs {
		out = append(out, model.ErrorLogLine{At: stamp(l.Timestamp), Service: l.ServiceName, Severity: l.Severity, Level: logmodel.LevelOf(l.Severity), Body: l.Body, TraceID: l.TraceId})
	}
	return out
}

// killsIn 这个服务的 Pod（按服务名对应规则 serviceresolve.Resolver.ServicePods 认）里，最近一次终止落在这段时间里的容器
// （快照只有每个容器最近的一次）；认不出这个服务的 Pod 时为空
func (s *Service) killsIn(clusterID, namespace, service string, from, to time.Time) []model.ErrorKill {
	out := []model.ErrorKill{}
	if s.snaps == nil || namespace == "" {
		return out
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return out
	}
	for _, p := range serviceresolve.Of(snap).ServicePods(namespace, service) {
		for _, c := range p.Containers {
			at, err := time.Parse(time.RFC3339, c.LastTerminationTime)
			if err != nil || at.Before(from) || !at.Before(to) {
				continue
			}
			out = append(out, model.ErrorKill{At: stamp(at), Pod: p.Summary.Name, Container: c.Name, Reason: c.LastTerminationReason})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// MarkKnown 标为已知
func (s *Service) MarkKnown(ctx context.Context, clusterID, fingerprint, actor string) error {
	if !model.ValidErrorFingerprint(fingerprint) {
		return model.ErrErrorGroupNotFound
	}
	ok, err := s.repo.SetKnown(ctx, clusterID, fingerprint, actor, s.now())
	if err != nil {
		return fmt.Errorf("标为已知: %w", err)
	}
	if !ok {
		// 分法加命名空间与环境之后还没再出现过的一种：页面上读的是旧指纹那一行，按新指纹还没记进库。先记进库（按旧指纹继承）再标
		if err := s.recordUnseen(ctx, clusterID, fingerprint); err != nil {
			return err
		}
		if ok, err = s.repo.SetKnown(ctx, clusterID, fingerprint, actor, s.now()); err != nil {
			return fmt.Errorf("标为已知: %w", err)
		}
		if !ok {
			return model.ErrErrorGroupNotFound
		}
	}
	return nil
}

// recordUnseen 按指纹在最近 7 天的分组里找到这一种并记进库（与每分钟刷新同样的写法，按旧指纹继承第一次出现与已知）；
// 找不到时返回 model.ErrErrorGroupNotFound。只查分组、样例、请求数三条（不要曲线与往日同时段）
func (s *Service) recordUnseen(ctx context.Context, clusterID, fp string) error {
	to := s.now().UTC().Truncate(time.Minute)
	res, err := s.query.errorGroups(ctx, clusterID, command.QueryTracesParams{
		TimeWindow: windowParams(to.Add(-command.MaxErrorGroupsWindow), to), Samples: 1, Limit: maxListGroups,
	}, pageCacheTTL)
	if err != nil {
		return err
	}
	for i := range res.Groups {
		g := &res.Groups[i]
		if Fingerprint(g.ErrorGroupKey) != fp {
			continue
		}
		if err := s.repo.UpsertGroup(ctx, groupRow(clusterID, res.Scheme, g)); err != nil {
			return fmt.Errorf("记下错误种类: %w", err)
		}
		return nil
	}
	return model.ErrErrorGroupNotFound
}

var _ ErrorGroups = (*Service)(nil)

// maxSearchGroups ⌘K 搜索最多在多少种里找（最近出现的在前）
const maxSearchGroups = 1000

// SearchCandidates ⌘K 搜索用：库里记着的错误种类（只要名目，不查次数）
func (s *Service) SearchCandidates(ctx context.Context, clusterID string) ([]model.ErrorGroupBrief, error) {
	groups, err := s.repo.ListGroups(ctx, clusterID, maxSearchGroups)
	if err != nil {
		return nil, fmt.Errorf("读错误种类: %w", err)
	}
	// 分法改之前记下的、现在已分成几种的那一行不再列（列现在的几种）
	split := map[string]bool{}
	for _, g := range groups {
		if g.LegacyFingerprint != "" {
			split[g.LegacyFingerprint] = true
		}
	}
	out := make([]model.ErrorGroupBrief, 0, len(groups))
	for _, g := range groups {
		if isLegacyRow(g) && split[g.Fingerprint] {
			continue
		}
		out = append(out, model.ErrorGroupBrief{Fingerprint: g.Fingerprint, Service: g.Service, Namespace: g.Namespace, Environment: g.Environment,
			Type: g.ErrorType, Operation: g.Operation, Call: g.Peer != ""})
	}
	return out, nil
}

// GroupBrief 库里记着的一种错误的名目（告警条件盯的对象要写出它是哪一种）；库里没有这一种时 found = false。
// 旧指纹那一行已过保留期时按现在分成的几种里最近出现的写（不写环境：旧指纹是几个环境合起来的）
func (s *Service) GroupBrief(ctx context.Context, clusterID, fingerprint string) (*model.ErrorGroupBrief, bool, error) {
	g, found, err := s.storedOrSuccessor(ctx, clusterID, fingerprint)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	env := g.Environment
	if g.Fingerprint != fingerprint {
		env = ""
	}
	return &model.ErrorGroupBrief{Fingerprint: fingerprint, Service: g.Service, Namespace: g.Namespace, Environment: env, Type: g.ErrorType,
		Operation: g.Operation, Call: g.Peer != "", Peer: g.Peer, Method: g.Method, StatusCode: g.StatusCode, Regrouped: Regrouped(g)}, true, nil
}

// ErrorGroupName 一种错误在 AI 步骤里写的名字（model.ErrorGroupBrief.StepTargetName）；库里没有或读失败时 ok = false
func (s *Service) ErrorGroupName(ctx context.Context, clusterID, fingerprint string) (string, bool) {
	b, found, err := s.GroupBrief(ctx, clusterID, fingerprint)
	if err != nil {
		log.Warn("读错误种类的名字失败", "cluster", clusterID, "fingerprint", fingerprint, "err", err)
		return "", false
	}
	if !found {
		return "", false
	}
	return b.StepTargetName(), true
}

// SetWatchers 接上告警条件：错误分组能反查「哪起事件在盯它」（条件过线晚于这一回开始时，回合里记不到那起事件）
func (s *Service) SetWatchers(w ConditionWatchers) { s.watchers = w }

// SetIncidentProgress 接上事件的调查进度（错误详情里挂着的那起事件查到哪一步）
func (s *Service) SetIncidentProgress(p IncidentProgress) { s.progress = p }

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
