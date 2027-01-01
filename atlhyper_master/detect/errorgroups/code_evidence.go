package errorgroups

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// CodeEvidence 定位到代码要的：这一种是哪个服务的、第一次出现、样例（含堆栈原文、日志与段上的 code.*、路由）与解析好的堆栈。
// 与错误详情同一个查询（同样的时间段命中同一份缓存），⛔ 不另写一份 ClickHouse 查询
type CodeEvidence struct {
	Namespace, Service, Environment string
	// FirstSeen 这种错误第一次出现（库里记的；没有时取这段时间里的）
	FirstSeen time.Time
	// EpisodeStart 看的这段时间对应的那一回什么时候开始（recurrenceOf 的 current）；还没有记下的回合为零值
	EpisodeStart time.Time
	// Samples 样例（没有 traces.read 时为空）
	Samples []apm.ErrorSample
	// Stack 第一个带认得出的调用栈的样例的堆栈；StackSample 是它在 Samples 里的下标（没有为 -1）
	Stack       *model.ErrorStack
	StackSample int
	// StackUnrecognized 有调用栈原文但格式认不出
	StackUnrecognized bool
}

// CodeEvidence 一种错误给定位到代码用的证据；没有这一种时 model.ErrErrorGroupNotFound
func (s *Service) CodeEvidence(ctx context.Context, q DetailQuery) (*CodeEvidence, error) {
	if !model.ValidErrorFingerprint(q.Fingerprint) {
		return nil, model.ErrErrorGroupNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, detailBudget)
	defer cancel()
	ref, err := s.lookupKey(ctx, q.ClusterID, q.Fingerprint, q.From, q.To)
	if err != nil {
		return nil, err
	}
	rules := rulesFor(q.From, q.To)
	res, err := s.query.errorGroups(ctx, q.ClusterID, ref.groupParams(command.QueryTracesParams{
		TimeWindow: windowParams(q.From, q.To), Series: true, BaselineDays: baselineDaysFor(rules), Samples: detailSamples,
	}), pageCacheTTL)
	if err != nil {
		return nil, err
	}
	out := &CodeEvidence{Namespace: ref.key.Namespace, Service: ref.key.Service, Environment: ref.key.Environment, StackSample: -1, Samples: []apm.ErrorSample{}}
	stat, ok := ref.pick(res.Groups)
	if ok {
		out.FirstSeen = stat.FirstAt
	}
	if ref.stored != nil && !ref.stored.FirstSeen.IsZero() && (out.FirstSeen.IsZero() || ref.stored.FirstSeen.Before(out.FirstSeen)) {
		out.FirstSeen = ref.stored.FirstSeen
	}
	if !q.CanReadContent {
		return out, nil
	}
	if out.EpisodeStart, err = s.episodeStart(ctx, q, ref, stat); err != nil {
		return nil, err
	}
	if !ok {
		return out, nil
	}
	out.Samples = stat.Samples
	if len(out.Samples) > detailSamples {
		out.Samples = out.Samples[:detailSamples]
	}
	for i, sm := range out.Samples {
		if sm.Stacktrace == "" {
			continue
		}
		if st := parseStack(sm.Stacktrace); st != nil {
			st.Source = sm.Source
			out.Stack, out.StackSample = st, i
			break
		}
		out.StackUnrecognized = true
	}
	return out, nil
}

// episodeStart 看的这段时间对应的那一回开始的时刻；没有为零值
func (s *Service) episodeStart(ctx context.Context, q DetailQuery, ref groupRef, stat apm.ErrorGroupStat) (time.Time, error) {
	at := q.Fingerprint
	if ref.stored == nil { // 库里没有这个指纹那一行：各回可能记在它以前的指纹下面
		view, err := s.loadStored(ctx, q.ClusterID)
		if err != nil {
			return time.Time{}, err
		}
		if stat.Service == "" {
			stat.ErrorGroupKey = ref.key // 这段时间一次都没有时，按认出来的分组键找
		}
		at = view.episodeFingerprint(&stat, q.Fingerprint)
	}
	eps, err := s.episodesOf(ctx, q.ClusterID, at)
	if err != nil {
		return time.Time{}, err
	}
	cur := recurrenceOf(eps, q.To, "").Current
	if cur == nil {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, cur.StartedAt)
}
