package agentproto

// 不在 K8s 里的机器送来的数据：机器只连主控，主控不解析、不落库，留在内存里等 Station 来取；
// Station 交给自己的采集器之后回一声，主控才对机器说收下了。旧版 Station 不来取，主控据此知道这个集群还接不了。
//
//	GET  /agent/ingest      长轮询，一次可以带回几批（MachineBatches）；没有时带回空的
//	POST /agent/ingest/ack  取走的几批各自怎样了（MachineReceipts）
const (
	PathMachineBatches  = "/agent/ingest"
	PathMachineReceipts = "/agent/ingest/ack"
)

// 一批数据是哪一种。机器自己的与它上面的应用的分开：不能让应用的数据当成机器的，也不能让应用多了把机器的挤掉
const (
	SignalMetrics = "metrics" // 机器自己的
	SignalLogs    = "logs"

	SignalAppTraces  = "app_traces" // 那台机器上的应用送给本机采集器的
	SignalAppMetrics = "app_metrics"
	SignalAppLogs    = "app_logs"
)

// 几种数据谁先谁后（SignalRank）：小的先交，占的地方也留给它
const (
	RankMetrics = iota
	RankLogs
	RankApps
)

// SignalRank 机器的指标 > 日志 > 应用的
func SignalRank(signal string) int {
	switch signal {
	case SignalMetrics:
		return RankMetrics
	case SignalLogs:
		return RankLogs
	}
	return RankApps
}

// MachineBatch 一台机器一次送来的，原样转交：Body 是 OTLP/HTTP 的请求体，压没压缩照 ContentEncoding
type MachineBatch struct {
	ID string `json:"id"` // 这一次转交的编号；同一批数据机器重送时是新的编号
	// 哪台机器：主控按它的令牌认的，⛔ 不看数据里自己写的
	MachineID   string `json:"machineId"`
	MachineName string `json:"machineName"`

	Signal          string `json:"signal"`
	ContentType     string `json:"contentType"`
	ContentEncoding string `json:"contentEncoding,omitempty"`
	Body            []byte `json:"body"`
}

// MachineBatches 取一次的响应
type MachineBatches struct {
	Batches []MachineBatch `json:"batches"`
}

// 取走的一批怎样了（MachineReceipt.Outcome）
const (
	// OutcomeStored 采集器收下了
	OutcomeStored = "stored"
	// OutcomeRefused 采集器明说不收，再送也一样（格式不对、它没有收这一种的地方）
	OutcomeRefused = "refused"
	// OutcomeLater 现在收不了，晚点再送
	OutcomeLater = "later"
)

// MachineReceipt 一批的回执；认不出的 Outcome 按 OutcomeLater 处理
type MachineReceipt struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
}

// MachineReceipts 回执的请求体
type MachineReceipts struct {
	Receipts []MachineReceipt `json:"receipts"`
}
