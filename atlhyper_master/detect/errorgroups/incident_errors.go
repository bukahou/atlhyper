package errorgroups

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// maxIncidentErrorsSpan 找一起事件的错误最多看多长（与错误页同一个上限）
const maxIncidentErrorsSpan = 7 * 24 * time.Hour

// IncidentErrorsQuery 一起事件挂着哪几种错误
type IncidentErrorsQuery struct {
	ClusterID  string
	IncidentID string
	Subject    string   // 主体的实体键
	Members    []string // 成员的实体键
	// Signals 这起事件的异常信号：哪些服务异常的是错误率（aiops.IsErrorRateSignal）
	Signals []aiops.MemberSignal
	// From、To 事件的时间段（aiops.EvidenceWindow，复发过的取这一轮）
	From, To time.Time
	// Watched 告警条件盯着的那一种错误的指纹；不是盯着错误的为空串
	Watched string
	// Service 只要这个对象（故障链的一环）自己出的错；空串 = 全部
	Service string
	// Affected Service 是被这起事件连带的对象（自己不是主体与成员）：它调主体、成员那几个服务失败的错误也算（按错误分组的对端认）
	Affected bool
	// Hidden 测试工具名单（交给 AtlHyper 自己的 AI 时带）
	Hidden testtools.List
}

// IncidentErrors 挂在一起事件上的错误，最主要的在前
type IncidentErrors struct {
	Items    []model.ErrorGroupItem
	From, To time.Time // 实际看的那一段
	// Truncated 种类太多只取到前面的一批：Items 为空时不能说成没有
	Truncated bool
}

// 一种错误按事件的服务与时间段认下来在哪一档（也是先后）
const (
	attachWatched   = iota // 告警条件盯的就是它
	attachChanged          // 出在错误率异常的服务上、不是平常那几种；或出在事件的服务上、以前从没出现过
	attachUsual            // 出在错误率异常的服务上、与平常一样多：这个服务没有别的错误可认时才算
	attachUnrelated        // 按服务与时间段认不算；回合上记着这起事件编号的仍算，排在最后
)

// ErrorsOfIncident 一起事件挂着哪几种错误：调查的上下文与事件页都从这里取，⛔ 别处不另写。直接按事件里的服务与时间段认，
// 不等每分钟的合并把编号补到回合上。依次：
//
//  1. 告警条件盯着的那一种；
//  2. 出在事件的服务（主体、成员）上、是服务端的错误，并且
//     这个服务异常的是错误率 ⇒ 除了平常就这么多的（已知的，或过去同一时段就有、没有变多的）都算；过去没有可比的也算，
//     失败的就是它们；
//     这个服务没有错误率异常（按时延、资源、K8s 状态开的）⇒ 只有这一段之前从没出现过的才算。又出现、变多不算：
//     零星出现的老错误多出一次就会被判成变多，而错误率并没有异常；
//  3. 错误率异常的服务只有平常那几种错误时，就是那几种；
//  4. 问的是被这起事件连带的服务（Affected）时，它调主体、成员失败的错误按错误率异常的服务同一条认（第 2、3 条）：
//     它就是因为这些调用失败才被连带的；
//  5. 某一回记着这起事件编号的（含对端、被连带对象的错误；记编号时用同一个判断，见 incidentMatcher）。回合记着别的事件不影响上面几条：一回只记最早遇上的那一起，
//     同一种错误接着引起下一起事件时，它同样是下一起的。
//
// 同名服务的另一个环境的不算。同一档里按次数从多到少
func (s *Service) ErrorsOfIncident(ctx context.Context, q IncidentErrorsQuery) (*IncidentErrors, error) {
	// 对齐到分钟：几次点开同一起进行中的事件用同一份查询缓存
	from, to := q.From.Truncate(time.Minute), q.To.Truncate(time.Minute)
	if to.Sub(from) > maxIncidentErrorsSpan {
		from = to.Add(-maxIncidentErrorsSpan)
	}
	if !to.After(from) {
		to = from.Add(time.Minute)
	}
	rules := rulesFor(from, to)
	res, err := s.query.errorGroups(ctx, q.ClusterID, command.QueryTracesParams{
		TimeWindow: windowParams(from, to), Series: true, BaselineDays: baselineDaysFor(rules), Samples: 1, Limit: maxListGroups,
	}, pageCacheTTL)
	if err != nil {
		return nil, err
	}
	stored, err := s.loadStored(ctx, q.ClusterID)
	if err != nil {
		return nil, err
	}
	fps, err := s.repo.IncidentFingerprints(ctx, q.ClusterID, q.IncidentID)
	if err != nil {
		return nil, fmt.Errorf("读记着这起事件的错误: %w", err)
	}
	baseline := map[apm.ErrorGroupKey]int64{}
	for _, b := range res.Baseline {
		baseline[b.ErrorGroupKey] = b.Count
	}
	requests := requestsOf(res)
	services := newIncidentServices(s.snapshot(q.ClusterID), q, from)

	var picked []attachedError
	distinct := map[[3]string]bool{} // 哪些服务有不是平常那几种的错误（有的话，平常那几种就不算）
	groups := visibleGroups(res.Groups, q.Hidden)
	for i := range groups {
		g := &groups[i]
		if !services.wanted(g) {
			continue
		}
		a := attachedError{item: s.item(itemInput{stat: g, fp: Fingerprint(g.ErrorGroupKey), baseline: baseline[g.ErrorGroupKey], requests: requests.of(g.ErrorGroupKey, false), from: from, to: res.To},
			stored, rules, false)}
		first, _ := seenRange(g, a.item.Fingerprint, stored)
		state := stateInput{windowFrom: from, firstSeen: first, count: g.Count, baselineCount: baseline[g.ErrorGroupKey], baselineDays: baselineDaysFor(rules), known: a.item.Known}
		of, errorRate := services.of(g)
		if !of && q.Affected && services.calls(g) {
			of, errorRate = true, true
		}
		a.recorded = sameKind(g, a.item.Fingerprint, func(fp string) bool { return slices.Contains(fps, fp) })
		a.tier = attachTier(state, a.item.Class, of, errorRate, sameKind(g, a.item.Fingerprint, func(fp string) bool { return fp == q.Watched }))
		if a.tier <= attachChanged {
			distinct[a.service()] = true
		}
		picked = append(picked, a)
	}
	picked = slices.DeleteFunc(picked, func(a attachedError) bool {
		return !a.recorded && (a.tier == attachUnrelated || (a.tier == attachUsual && distinct[a.service()]))
	})
	sort.SliceStable(picked, func(i, j int) bool {
		if picked[i].tier != picked[j].tier {
			return picked[i].tier < picked[j].tier
		}
		return picked[i].item.Count > picked[j].item.Count
	})
	out := &IncidentErrors{Items: make([]model.ErrorGroupItem, len(picked)), From: from, To: to, Truncated: res.Truncated}
	for i, a := range picked {
		out.Items[i] = a.item
	}
	return out, nil
}

// attachedError 一种错误与它算不算这起事件的；recorded = 某一回记着这起事件的编号（不论哪一档都算，档只定先后）
type attachedError struct {
	item     model.ErrorGroupItem
	tier     int
	recorded bool
}

func (a attachedError) service() [3]string {
	return [3]string{a.item.Namespace, a.item.Service, a.item.Environment}
}

// attachTier 一种错误在哪一档（规则见 ErrorsOfIncident）：of = 出在事件的服务上，errorRate = 那个服务异常的是错误率
func attachTier(in stateInput, class string, of, errorRate, watched bool) int {
	switch {
	case watched:
		return attachWatched
	case !of || class != model.ErrorClassServer:
		return attachUnrelated
	case errorRate && usualError(in):
		return attachUsual
	case errorRate, !in.firstSeen.Before(in.windowFrom):
		return attachChanged
	}
	return attachUnrelated
}

// usualError 平常就这么多：标了已知，或过去同一时段就有；两种都要没有变多、也不是这一段才第一次出现。过去没有可比的不算平常
func usualError(in stateInput) bool {
	days := observedBaselineDays(in)
	if !in.firstSeen.Before(in.windowFrom) || rising(in.count, in.baselineCount, days) {
		return false
	}
	return in.known || (days > 0 && in.baselineCount > 0)
}

// sameKind 这一种错误现在的指纹，或分法改之前它的指纹（predecessorsOf），是不是要找的那一种
func sameKind(g *apm.ErrorGroupStat, fingerprint string, wanted func(string) bool) bool {
	if wanted(fingerprint) {
		return true
	}
	return slices.ContainsFunc(predecessorsOf(g), func(p predecessor) bool { return wanted(p.fp) })
}

// incidentServices 一起事件的主体与成员：认一种错误出在不在它们上面、那个服务异常的是不是错误率
type incidentServices struct {
	snap      *cluster.ClusterSnapshot
	entities  []*serviceEntity
	errorRate map[string]bool // 错误率异常的实体键
	lane      *serviceEntity  // 只要这个对象的；nil = 全部
	matched   map[[3]string][2]bool
}

func newIncidentServices(snap *cluster.ClusterSnapshot, q IncidentErrorsQuery, from time.Time) *incidentServices {
	s := &incidentServices{snap: snap, errorRate: map[string]bool{}, matched: map[[3]string][2]bool{}}
	keys := append([]string{q.Subject}, q.Members...)
	for _, sig := range q.Signals {
		if aiops.IsErrorRateSignal(sig.Metric) && !sig.LastSeen.Before(from) { // 上一轮的信号不算这一轮的
			s.errorRate[sig.EntityKey] = true
			keys = append(keys, sig.EntityKey)
		}
	}
	seen := map[string]bool{"": true}
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			s.entities = append(s.entities, serviceEntityOf(k))
		}
	}
	if q.Service != "" {
		s.lane = serviceEntityOf(q.Service)
	}
	return s
}

// wanted 要不要这个服务的错误（只看一环时，只要那一环自己出的）
func (s *incidentServices) wanted(g *apm.ErrorGroupStat) bool {
	return s.lane == nil || s.same(s.lane, g, workloadOfService(s.snap, g.Namespace, g.Service))
}

// of 这种错误是不是出在事件的服务上；errorRate = 那个服务异常的是错误率
func (s *incidentServices) of(g *apm.ErrorGroupStat) (of, errorRate bool) {
	id := [3]string{g.Namespace, g.Service, g.Environment}
	if hit, ok := s.matched[id]; ok {
		return hit[0], hit[1]
	}
	workload := workloadOfService(s.snap, g.Namespace, g.Service)
	for _, e := range s.entities {
		if s.same(e, g, workload) {
			of, errorRate = true, errorRate || s.errorRate[e.entityKey]
		}
	}
	s.matched[id] = [2]bool{of, errorRate}
	return of, errorRate
}

// calls 这种错误是不是调事件的服务（主体、成员）失败
func (s *incidentServices) calls(g *apm.ErrorGroupStat) bool {
	peer, ok := peerServiceOf(s.snap, g)
	if !ok {
		return false
	}
	workload := workloadOfService(s.snap, peer.Namespace, peer.Name)
	return slices.ContainsFunc(s.entities, func(e *serviceEntity) bool {
		return e.isService(s.snap, peer.Namespace, peer.Name, peer.Env, workload)
	})
}

// same 这种错误出在这个对象上（serviceEntity.isService）。对象自己不带环境（工作负载、K8s Service）时再排除同名服务的另一个环境：
// 事件里同名的服务成员带着环境、却没有这一个；或这个环境的服务落在另一个工作负载上
func (s *incidentServices) same(e *serviceEntity, g *apm.ErrorGroupStat, workload string) bool {
	if !e.isService(s.snap, g.Namespace, g.Service, g.Environment, workload) {
		return false
	}
	if id, ok := aiops.ParseServiceKey(e.entityKey); g.Environment == "" || (ok && id.Env != "") {
		return true
	}
	others := false
	for _, m := range s.entities {
		if id, ok := aiops.ParseServiceKey(m.entityKey); ok && id.Env != "" && id.Name == g.Service && (g.Namespace == "" || id.Namespace == g.Namespace) {
			if id.Env == g.Environment {
				return true
			}
			others = true
		}
	}
	if others {
		return false
	}
	if s.snap == nil || g.Namespace == "" {
		return true
	}
	at, own := serviceresolve.Of(s.snap).ResolveServiceEnv(g.Namespace, g.Service, &g.Environment).ObjectKey(), e.workload(s.snap)
	return at == "" || own == "" || at == own
}
