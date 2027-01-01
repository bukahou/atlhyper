package metrics

import "time"

// nodeMetricsDueAfter 起来之后多久还一次都没收到就不对了：Agent 一台一台换，每 15 秒抓一次，送不出去时攒着重发
const nodeMetricsDueAfter = 5 * time.Minute

// NodeMetricsDue 各台节点上的 Agent 该把节点指标送到了没有。since 是装了 Agent 的那种装法里 Station 起来的时刻，零值 = 没有装
func NodeMetricsDue(since, now time.Time) bool {
	return !since.IsZero() && now.Sub(since) >= nodeMetricsDueAfter
}
