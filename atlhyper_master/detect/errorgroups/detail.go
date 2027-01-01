// detail.go 一种错误的详情：样本、分布、日志与容器被终止的记录。

package errorgroups

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/machine"
)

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
	var all func() (*apm.ErrorGroupsResult, error) // 上下游的关联要看同一段时间的各种错误
	if q.CanReadContent {
		all = s.query.errorGroupsLater(ctx, q.ClusterID, allGroupsParams(q.From, q.To, rules), pageCacheTTL)
	}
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
		Group: s.item(itemInput{stat: &stat, fp: q.Fingerprint, baseline: ref.baselineOf(res.Baseline), requests: requestsOf(res).of(stat.ErrorGroupKey, ref.legacy), from: res.From, to: res.To},
			view, rules, q.CanReadContent),
		SplitInto: []model.ErrorGroupRef{},
		From:      stamp(res.From), To: stamp(res.To), StepSeconds: res.StepSeconds, Rules: rules,
		Kills: []model.ErrorKill{}, Dimensions: spread, DimensionsOnly: only,
		Samples: []model.ErrorSampleView{}, Logs: []model.ErrorLogLine{}, Episodes: []model.ErrorEpisodeView{},
		Locks: model.ErrorDetailLocks{Content: !q.CanReadContent, Logs: !q.CanReadLogs},
	}
	out.Outside = s.outsideOf(q.ClusterID, apm.ServiceRef{Namespace: stat.Namespace, Name: stat.Service, Environment: stat.Environment})
	out.SplitInto, out.SplitBy = s.splitInto(ctx, q.ClusterID, ref)
	out.Quiet = out.Group.Count == 0
	out.Regrouped = out.Quiet && Regrouped(stored)
	if q.CanReadContent {
		out.Group.Related = relatedInWindow(q, all)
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
func relatedInWindow(q DetailQuery, unfiltered func() (*apm.ErrorGroupsResult, error)) []model.ErrorRelation {
	all, err := unfiltered()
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
		TraceID:    sm.TraceID, Limit: maxLogLines, Kind: command.LogKindApp, // 一条链路里的日志只有应用自己报的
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

// outsideOf 出错的服务跑在外面的哪几台机器上；集群里的、取不到快照的为 nil
func (s *Service) outsideOf(clusterID string, ref apm.ServiceRef) *model.ServiceOutside {
	if s.snaps == nil || !machine.IsOutside(ref.Namespace) {
		return nil
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil
	}
	return model.OutsideInSnapshot(snap.OTel, nil, ref)
}
