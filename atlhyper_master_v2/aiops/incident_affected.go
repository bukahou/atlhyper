// incident_affected.go 被这起事件连带的对象：来源、每轮记到哪、上限与各种状态。

package aiops

import "time"

// 被连带对象的证据来源（IncidentAffected.Source、IncidentDetail.ImpactsUnchecked）
const (
	ImpactSourceCallerEdge = "caller_edge" // 调用一侧的边：它调成员（或路径上的服务）失败
	ImpactSourceIngressSLO = "ingress_slo" // 入口的请求统计：5xx
	ImpactSourceProbe      = "probe"       // 外部探测：连续失败
)

// ImpactSources 全部证据来源（排序）
var ImpactSources = []string{ImpactSourceCallerEdge, ImpactSourceIngressSLO, ImpactSourceProbe}

// ImpactRoundEvaluated 一起事件算过被连带对象（哪一类证据都没取到也记），与证据类别记在同一处：
// 有它而一类证据都没取到 = 没取到调用数据；连它都没有 = 没算过（改版前就结束的事件）
const ImpactRoundEvaluated = "evaluated"

// IncidentImpactsMax 每起事件最多记几个被连带的对象（与记下的 K8s 事件同一个量级）：到上限后不再新增（已有的照常更新），
// 并记一条 ImpactRoundCapped，详情据此写「只记了前 N 个」
const IncidentImpactsMax = IncidentK8sEventsMax

// ImpactRoundCapped 一起事件的被连带对象到了上限、有新对象没记上（与证据类别记在同一处）
const ImpactRoundCapped = "capped"

// 被连带一栏的情况（IncidentDetail.ImpactsStatus）
const (
	ImpactsStatusOK          = "ok"
	ImpactsStatusNoData      = "no_data"
	ImpactsStatusUnderRoot   = "under_root"
	ImpactsStatusNotRecorded = "not_recorded"
)

// IncidentAffected 被一起事件连带、自己没开事件的对象：不是事件，不单独发通知，只作为源头的影响范围出现
type IncidentAffected struct {
	EntityKey string `json:"entityKey"`
	Kind      string `json:"kind"` // service / ingress / external
	// Name、Environment 显示用（EntityLabel）：读出时按 EntityKey 填
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// Via 经它连带上的那个对象（成员或路径上的上一个对象，实体键）；Edge 那一步的边：calls / routes_to / serves
	Via string `json:"via"`
	// ViaName、ViaEnvironment Via 显示用的名字与环境（EntityLabel）
	ViaName        string    `json:"viaName"`
	ViaEnvironment string    `json:"viaEnvironment"`
	Edge           string    `json:"edge"`
	FirstSeen      time.Time `json:"firstSeen"`
	LastSeen       time.Time `json:"lastSeen"`
	// FailedCalls 各轮里最大的失败次数：服务 = 调它失败的次数（最近 15 分钟），入口 = 5xx 次数（最近 5 分钟），域名 = 连续失败次数
	FailedCalls int64 `json:"failedCalls"`
	// PeakErrorPct 各轮里最高的错误率（百分数）；域名为 nil
	PeakErrorPct *float64 `json:"peakErrorPct"`
	Source       string   `json:"source"` // ImpactSource*
}

// IncidentAffectedUpdate 一起事件的被连带对象变了（发给通知：源头那条的影响范围写上）；EntityKeys 是这起事件进行期间记下的全部
type IncidentAffectedUpdate struct {
	ClusterID  string
	IncidentID string
	EntityKeys []string
}
