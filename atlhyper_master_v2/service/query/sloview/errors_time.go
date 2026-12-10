package sloview

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	slomodel "AtlHyper/model_v3/slo"
)

// maxErrorPeaks 「最多的几格」最多给几格
const maxErrorPeaks = 3

// TraceLookup 一个 K8s Service 在链路里的名字；没有链路数据时 ok = false
type TraceLookup func(namespace, name string) (traced string, ok bool)

// ErrorsOverTime GET /api/v2/slo/domains/errors 与 AI 的 query_slo 共用：入口在查看窗口里的 5xx（与 4xx）按时间的分布。
// 格取快照里查看窗口那一档的历史（Agent 预先算好、扣过探测，与表里的数同一次采集），不另查 Agent；
// 目标窗口的坏请求数取表里同一个数（assessDomain 的取法），查看窗口就是目标窗口时各格相加等于它
func ErrorsOverTime(ctx context.Context, src Source, clusterID, host, timeRange string, traced TraceLookup) (*model.SLODomainErrorsResponse, error) {
	return errorsOverTime(ctx, src, clusterID, host, timeRange, traced, time.Now())
}

func errorsOverTime(ctx context.Context, src Source, clusterID, host, timeRange string, traced TraceLookup, now time.Time) (*model.SLODomainErrorsResponse, error) {
	v := view{src: src}
	targetMap, err := v.loadTargetMap(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 目标: %w", err)
	}
	target := resolveTarget(targetMap, host)
	mappings, err := src.GetSLORouteMappingsByDomain(ctx, clusterID, host)
	if err != nil {
		return nil, fmt.Errorf("读路由映射: %w", err)
	}
	snap, err := src.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 OTel 快照: %w", err)
	}

	span, step := slomodel.WindowDuration(timeRange), slomodel.WindowBucket(timeRange)
	viewStart := now.Add(-span)
	out := &model.SLODomainErrorsResponse{
		Host: host, Window: timeRange, StepSeconds: int(step / time.Second),
		From: stamp(viewStart), To: stamp(now),
		Buckets: []model.SLOErrorBucket{}, Peaks: []model.SLOErrorBucket{}, Backends: []model.SLOErrorBackend{},
	}
	out.Target.WindowDays = target.WindowDays
	targetKey, _ := slomodel.TargetWindow(target.WindowDays)
	out.Target.Window, out.Target.SameWindow = targetKey, targetKey == timeRange
	if snap == nil || snap.SLOWindows == nil || step <= 0 {
		return out, nil
	}

	var windowed []slomodel.IngressSLO
	w := snap.SLOWindows[timeRange]
	if w != nil {
		windowed = w.Current
	}
	keys := ServiceKeysForDomain(host, IngressForLookup(windowed, snap.SLOIngress), mappings)

	// 目标窗口的坏请求数：与表里同一个数（目标窗口那一档里这几个后端的 5xx 相加）
	if win, collected := newTargetWindows(snap).lookup(target.WindowDays); collected {
		var bad int64
		for key := range keys {
			if ing, ok := win[key]; ok && ing.TotalRequests > 0 {
				bad += ing.TotalErrors
			}
		}
		out.Target.Bad = &bad
	}

	perBackend := map[string]int64{}
	for key := range keys {
		perBackend[key] = 0
	}
	if w != nil {
		out.Collected = true
		out.Buckets = errorBuckets(w.History, keys, viewStart, now, step, perBackend)
	}
	for _, b := range out.Buckets {
		out.Total5xx += b.Errors5xx
		out.Total4xx += b.Errors4xx
		out.Requests += b.Requests
	}
	for i := range out.Buckets {
		if out.Total5xx > 0 {
			out.Buckets[i].SharePct = math.Round(float64(out.Buckets[i].Errors5xx)/float64(out.Total5xx)*1000) / 10
		}
	}
	out.Peaks = errorPeaks(out.Buckets)
	out.Backends = errorBackends(perBackend, traced)
	return out, nil
}

// errorBuckets 从查看窗口开头所在的整格到现在、每格一个（没有点的格是 0）；这几个后端的点按格相加，各后端的 5xx 记进 perBackend。
// Agent 的这一档最多缓存不到一格（见 Agent 的 sloWindowConfigs），点最早只会早一格：从最早的点所在的格开始，相加才等于表里的数
func errorBuckets(history []slomodel.SLOHistoryPoint, keys map[string]bool, viewStart, now time.Time, step time.Duration, perBackend map[string]int64) []model.SLOErrorBucket {
	first := viewStart.Truncate(step)
	earliest := first.Add(-step)
	for _, p := range history {
		if keys[p.ServiceKey] && !p.Timestamp.Before(earliest) && p.Timestamp.Before(first) {
			first = p.Timestamp.Truncate(step)
		}
	}
	out := []model.SLOErrorBucket{}
	index := map[int64]int{}
	for from := first; from.Before(now); from = from.Add(step) {
		to := from.Add(step)
		if to.After(now) {
			to = now
		}
		index[from.Unix()] = len(out)
		out = append(out, model.SLOErrorBucket{From: stamp(from), To: stamp(to)})
	}
	for _, p := range history {
		if !keys[p.ServiceKey] {
			continue
		}
		i, ok := index[p.Timestamp.Truncate(step).Unix()]
		if !ok {
			continue
		}
		out[i].Errors5xx += p.TotalErrors
		out[i].Errors4xx += p.ClientErrors
		out[i].Requests += p.TotalRequests
		perBackend[p.ServiceKey] += p.TotalErrors
	}
	return out
}

// errorPeaks 5xx 最多的几格（一样多时早的在前）
func errorPeaks(buckets []model.SLOErrorBucket) []model.SLOErrorBucket {
	peaks := []model.SLOErrorBucket{}
	for _, b := range buckets {
		if b.Errors5xx > 0 {
			peaks = append(peaks, b)
		}
	}
	sort.SliceStable(peaks, func(i, j int) bool { return peaks[i].Errors5xx > peaks[j].Errors5xx })
	if len(peaks) > maxErrorPeaks {
		peaks = peaks[:maxErrorPeaks]
	}
	return peaks
}

// errorBackends 入口背后的服务（5xx 多的在前，一样多按名字）：带上有没有链路数据与链路里的名字；不是「命名空间/名字」的键（对不上路由时的域名本身）不列
func errorBackends(perBackend map[string]int64, traced TraceLookup) []model.SLOErrorBackend {
	out := []model.SLOErrorBackend{}
	for key, n := range perBackend {
		ns, svc := slomodel.SplitServiceKey(key)
		if ns == "" || svc == "" {
			continue
		}
		b := model.SLOErrorBackend{Namespace: ns, Service: svc, Errors5xx: n}
		if traced != nil {
			b.TraceService, b.HasTraces = traced(ns, svc)
			if !b.HasTraces {
				b.TraceService = ""
			}
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Errors5xx != out[j].Errors5xx {
			return out[i].Errors5xx > out[j].Errors5xx
		}
		return out[i].Namespace+"/"+out[i].Service < out[j].Namespace+"/"+out[j].Service
	})
	return out
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }
