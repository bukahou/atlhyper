package errorgroups

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 「都出在哪」的门槛：一个 Pod 占到 mostlyPodPct 算绝大多数在它上面；最多的不超过最少的 evenPodsRatio 倍算比例相近
const (
	mostlyPodPct  = 80.0
	evenPodsRatio = 2
)

// concentrationOf 出错的请求都出在哪，归纳成一种。dims 每个维度只有次数最多的几个取值，可能凑不满 total（取值太多、有的请求没带）：
// 凑不满时不说「几个 Pod 都有」，除非其中一个已经占绝大多数
func concentrationOf(dims []apm.ErrorDimension, total int64) model.ErrorConcentration {
	if total <= 0 {
		return model.ErrorConcentration{Kind: model.ErrorAtNothing}
	}
	var pods []apm.ErrorDimension
	nodes, covered := 0, int64(0)
	node := ""
	for _, d := range dims {
		switch d.Field {
		case apm.ErrorDimPod:
			pods = append(pods, d)
			covered += d.Count
		case apm.ErrorDimNode:
			nodes++
			if d.Count >= total {
				node = d.Value // 出错的请求全在这一个节点上
			}
		}
	}
	if len(pods) == 0 && nodes == 0 {
		return model.ErrorConcentration{Kind: model.ErrorAtUnknown}
	}
	if len(pods) == 1 && pods[0].Count >= total {
		return model.ErrorConcentration{Kind: model.ErrorAtOnePod, Pod: pods[0].Value, Node: node, Pods: 1}
	}
	if node != "" {
		return model.ErrorConcentration{Kind: model.ErrorAtOneNode, Node: node, Pods: len(pods)}
	}
	if len(pods) == 0 {
		return model.ErrorConcentration{Kind: model.ErrorAtNoPattern}
	}
	most, least := pods[0], pods[0]
	for _, p := range pods[1:] {
		if p.Count > most.Count {
			most = p
		}
		if p.Count < least.Count {
			least = p
		}
	}
	if share := pct(most.Count, total); share >= mostlyPodPct {
		return model.ErrorConcentration{Kind: model.ErrorAtMostlyPod, Pod: most.Value, Pods: len(pods), Pct: share}
	}
	switch {
	case covered < total:
		return model.ErrorConcentration{Kind: model.ErrorAtNoPattern}
	case most.Count <= evenPodsRatio*least.Count:
		return model.ErrorConcentration{Kind: model.ErrorAtEvenPods, Pods: len(pods)}
	}
	return model.ErrorConcentration{Kind: model.ErrorAtSeveralPods, Pods: len(pods)}
}

// episodeRecordDelay 一种错误出现后最迟多久会记成一回（刷新的间隔、滞后与一次补查的最长一段，再留一点余量）
const episodeRecordDelay = 15 * time.Minute

// recurrenceOf 这段时间（结束于 to）对应哪一回、之前还有几回。episodes 新的在前，最多 maxEpisodes 回；
// firstSeen 是这种错误第一次出现的时刻：比记下来的最早一回还早时，更早的那些没有单独记成一回（SeenBefore）
func recurrenceOf(episodes []model.ErrorEpisodeView, to time.Time, firstSeen string) model.ErrorRecurrence {
	out := model.ErrorRecurrence{}
	end := stamp(to)
	recordedFrom := stamp(to.Add(-episodeRecordDelay))
	if len(episodes) > 0 {
		recordedFrom = episodes[len(episodes)-1].StartedAt
	}
	out.SeenBefore = firstSeen != "" && firstSeen < recordedFrom // RFC 3339（UTC、到秒）按字面即按时间
	for i := range episodes {
		if episodes[i].StartedAt >= end {
			continue
		}
		out.Current = &episodes[i]
		if i+1 < len(episodes) {
			out.Previous = &episodes[i+1]
		}
		out.Earlier = len(episodes) - i - 1
		out.EarlierAtLeast = len(episodes) >= maxEpisodes
		return out
	}
	return out
}

// sampleCommonOf 几条样例有什么相同；service / operation 是这种错误自己的服务与操作
func sampleCommonOf(samples []model.ErrorSampleView, service, operation string) model.ErrorSampleCommon {
	if len(samples) == 0 {
		return model.ErrorSampleCommon{}
	}
	first := samples[0]
	out := model.ErrorSampleCommon{SameMessage: true, Message: first.Message, SameRequest: true, RootService: first.RootService, RootOperation: first.RootOperation}
	for _, sm := range samples[1:] {
		out.SameMessage = out.SameMessage && sm.Message == first.Message
		out.SameRequest = out.SameRequest && sm.RootService == first.RootService && sm.RootOperation == first.RootOperation
	}
	if !out.SameMessage {
		out.Message = ""
	}
	if !out.SameRequest || (first.RootService == service && first.RootOperation == operation) {
		out.RootService, out.RootOperation = "", ""
	}
	return out
}

// episodesOf 一种错误最近 maxEpisodes 回（新的在前）
func (s *Service) episodesOf(ctx context.Context, clusterID, fingerprint string) ([]model.ErrorEpisodeView, error) {
	eps, err := s.repo.ListEpisodes(ctx, clusterID, fingerprint, maxEpisodes)
	if err != nil {
		return nil, fmt.Errorf("读错误回合: %w", err)
	}
	out := make([]model.ErrorEpisodeView, 0, len(eps))
	for _, e := range eps {
		v := model.ErrorEpisodeView{StartedAt: stamp(e.StartedAt), Count: e.Count, IncidentID: e.IncidentID}
		if !e.EndedAt.IsZero() {
			v.EndedAt = stamp(e.EndedAt)
		}
		out = append(out, v)
	}
	return out, nil
}

// incidentOf 详情里挂着的那起事件：还开着的这一回记下的（或盯着它的条件开的），没有时取这段时间对应的那一回的；没有为 nil
func (s *Service) incidentOf(ctx context.Context, q DetailQuery, d *model.ErrorGroupDetail) *model.ErrorIncidentView {
	id := d.Group.IncidentID
	if id == "" && d.Recurrence.Current != nil {
		id = d.Recurrence.Current.IncidentID
	}
	if id == "" || !q.WithIncident || s.progress == nil {
		return nil
	}
	return s.progress.ErrorIncident(ctx, id, q.CanReadInvestigation)
}
