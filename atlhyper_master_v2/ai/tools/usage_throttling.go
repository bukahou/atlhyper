package tools

import "AtlHyper/atlhyper_master/shared/model"

// usageThrottling 一个 Pod 或工作负载被限流的情况。Collected 为 false 时没有数，Note 说为什么
type usageThrottling struct {
	Collected  bool                 `json:"collected"`
	Containers []containerThrottled `json:"containers,omitempty"`
	Note       string               `json:"note,omitempty"`
}

// containerThrottled 一个容器；没有数时只有 note
type containerThrottled struct {
	Container string `json:"container"`
	// ThrottledPct 被限过的时间段占百分之几，各 Pod 合起来；WorstPct 是最厉害的那个 Pod 的
	ThrottledPct   *float64 `json:"throttledPct,omitempty"`
	WorstPod       *string  `json:"worstPod,omitempty"`
	WorstPct       *float64 `json:"worstPct,omitempty"`
	StoppedSeconds *float64 `json:"stoppedSeconds,omitempty"`
	Note           string   `json:"note,omitempty"`
}

// 没有数的几种情形。用量看不出来被限没有：它是约 30 秒一次的平均，贴着上限时多半被限过，远低于上限也排除不了短时间用满
const (
	throttlingNotSupported = "这个集群的 Station 版本较旧，容器被限流没有采集，不能说没有被限流。用量是约 30 秒一次的平均：贴着上限时多半被限过，远低于上限也排除不了短时间用满被限"
	throttlingNotFound     = "容器被限流的情况这一次没查到（查询失败），不能说没有被限流"
	throttlingNoData       = "设了 CPU 上限，这段时间没有采到被限流的数（没有装这项采集、当时不在，或时间太短），不能说没有被限流"
	throttlingUnlimited    = "没有设 CPU 上限，不会被限流"
)

// throttlingOf 与页面同一份（CPU 曲线带的）；nil = 旧版 Station 不带
func throttlingOf(t *model.PodThrottling) usageThrottling {
	switch {
	case t == nil:
		return usageThrottling{Note: throttlingNotSupported}
	case t.Status == model.ThrottlingFailed:
		return usageThrottling{Note: throttlingNotFound}
	case t.Status == model.ThrottlingNoData:
		return usageThrottling{Note: throttlingNoData}
	}
	out := usageThrottling{Collected: true}
	for _, c := range t.Containers {
		one := containerThrottled{Container: c.Name, ThrottledPct: c.Pct, WorstPod: c.WorstPod, WorstPct: c.WorstPct, StoppedSeconds: c.StoppedSeconds}
		switch c.Status {
		case model.ThrottlingNoLimit:
			one.Note = throttlingUnlimited
		case model.ThrottlingNoData:
			one.Note = throttlingNoData
		}
		out.Containers = append(out.Containers, one)
	}
	return out
}
