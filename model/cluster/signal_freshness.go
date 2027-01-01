package cluster

import "time"

// SignalFreshness 各信号最近一条数据的时间戳。
//
// 之所以三个信号都要：metrics 是 Collector 主动拉取的，只要节点活着就一定有数据；
// traces / logs 由请求触发，安静一段时间很正常。两者的非对称正好能区分
// 「没人访问」和「采集链路断了」—— 单看某一个信号是分不出来的。
type SignalFreshness struct {
	MetricsAt time.Time `json:"metricsAt"`
	TracesAt  time.Time `json:"tracesAt"`
	LogsAt    time.Time `json:"logsAt"`
	// EarliestAt 三个信号都还留着的最早时间（各表最早一条里取最晚的）；查不到为零值
	EarliestAt time.Time `json:"earliestAt"`
	// EarliestRetentionSeconds EarliestAt 所在那张表的数据留多久（按表自己的 TTL）：主控据此分清更早的是过了保留期、还是那时没在收。
	// 0 = 没设保留期、不会删；旧版 Agent 不报为 nil
	EarliestRetentionSeconds *int64 `json:"earliestRetentionSeconds,omitempty"`
}
