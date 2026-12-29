package model

// ServiceReleases GET /api/v2/observe/services/{namespace}/{name}/releases：服务详情图上的发布标记与每次发布前后的对比
type ServiceReleases struct {
	// Workload 服务背后的工作负载（实体键）；认不出时为空串，Releases 为空
	Workload string `json:"workload"`
	// SideMinutes 发布前后各比多长
	SideMinutes int `json:"sideMinutes"`
	// VerdictMinRequests / VerdictMinMinutes 下「变坏」结论的样本门槛：发布后至少这么多请求、这么长时间（不满时只给数）
	VerdictMinRequests int `json:"verdictMinRequests"`
	VerdictMinMinutes  int `json:"verdictMinMinutes"`
	// Releases 时间窗里的发布，新的在前（同一个对象一分钟内的几次发布合成一次）
	Releases []ServiceRelease `json:"releases"`
}

// ServiceRelease 一次发布
type ServiceRelease struct {
	At     string     `json:"at"`
	Change ChangeItem `json:"change"`
	// Compare 前后对比；一次最多比最新的几次，更早的为 null
	Compare *ReleaseCompare `json:"compare"`
}

// 前后对比的结果
const (
	ReleaseCompareOK     = "ok"
	ReleaseCompareFailed = "failed" // 查服务统计失败
)

// ReleaseCompare 发布前、后各一段时间的请求量、错误率、P95、P99，与发布后变没变坏。后台算好存着的用存着的（ReleaseCheck），没有的（刚发布、以前的发布）按时间窗现查
type ReleaseCompare struct {
	Status string         `json:"status"`
	Before *ReleaseWindow `json:"before"`
	After  *ReleaseWindow `json:"after"`
	// Lately 发布前最后几分钟：只在前后有一边高过平时时才查（看是不是发布前就那样）；没查为 null
	Lately *ReleaseWindow `json:"lately"`
	// Settled 换完之后那一段（到 After 为止）：只在整个发布后看着变差时才查，分清是换版那几分钟的事还是新版的事；没查为 null，到最后都没换完的请求数为 0
	Settled *ReleaseWindow `json:"settled"`
	// Switching 换版那几分钟（发布起到 Settled 为止）；没查 Settled 时为 null
	Switching *ReleaseSwitching `json:"switching"`
	// Verdict 发布后变没变坏（查不到数时为 null）
	Verdict *ReleaseVerdict `json:"verdict"`
}

// ReleaseSwitching 换版那几分钟：从发布起，到换完后再过几分钟（刚起来的慢、旧的停下来时断掉的请求都算换版的事）
type ReleaseSwitching struct {
	Minutes  int   `json:"minutes"`
	Requests int64 `json:"requests"`
	Failed   int64 `json:"failed"` // 其中失败了几个
}

// 发布后变没变坏
const (
	ReleaseVerdictWorse      = "worse"       // 发布后的错误率或 P99 高过这个服务平时范围的上沿，并且不是发布前就那样
	ReleaseVerdictAlready    = "already"     // 发布前就高过，之后没有明显更高：不是这次发布带来的
	ReleaseVerdictBetter     = "better"      // 发布前高过，之后回到了平时范围以内
	ReleaseVerdictBlip       = "blip"        // 只在换版那几分钟高过，换完之后没有
	ReleaseVerdictNormal     = "normal"      // 都在平时范围以内
	ReleaseVerdictFewSamples = "few_samples" // 发布后（看着变差的，换完之后）的时长或请求数不满门槛：只给数，不下结论
	ReleaseVerdictNoBaseline = "no_baseline" // 发布那一刻这个服务还没有学好的平时范围：判不了
	// ReleaseVerdictNotRecorded 这次发布没有记下当时的平时范围（记下这一项之前的发布）：只给数
	ReleaseVerdictNotRecorded = "not_recorded"
)

// ReleaseUsualRange 发布那一刻这个服务一项指标平时的范围（记在发布的变更记录里，之后一直拿它判变没变坏，结论不随基线后来的变化而变）
type ReleaseUsualRange struct {
	Metric   string  `json:"metric"`   // errorPct / p99Ms
	High     float64 `json:"high"`     // 平时范围的上沿（错误率是 0–100 的百分数，P99 是毫秒）
	Learning bool    `json:"learning"` // 当时基线还在学：这一项判不了
}

// ReleaseVerdict 发布后变没变坏：按发布那一刻这个服务平时的范围判（与服务详情「不正常的指标」同一个判据），发布前就高过的不算；只看错误率与 P99 往上走
type ReleaseVerdict struct {
	Status string `json:"status"`
	// Metrics 判了的几项（样本不够、判不了时为空）
	Metrics []ReleaseVerdictMetric `json:"metrics"`
}

// ReleaseVerdictMetric 一项的判法：发布后的值与平时范围的上沿（错误率是 0–100 的百分数，P99 是毫秒）
type ReleaseVerdictMetric struct {
	Metric string  `json:"metric"` // errorPct / p99Ms / requests（请求几乎没了：After 之后每分钟几个，High 发布前每分钟几个）
	After  float64 `json:"after"`
	High   float64 `json:"high"`
	Worse  bool    `json:"worse"` // 这次发布带来的变差
	// Already 发布前就高过上沿：之后没有明显更高，或回来了
	Already bool `json:"already"`
	// Blip 只在换版那几分钟高过，换完之后没有
	Blip bool `json:"blip"`
	// ByChance 高过上沿的只是碰巧几个请求，不算变慢、错误变多
	ByChance bool `json:"byChance"`
	// Slight 高过上沿，可是比发布前只慢了几毫秒，感觉不到，不算变慢
	Slight bool `json:"slight"`
	// Daily 高过上沿，可是前几天这个时候都这样；Mix 高过上沿的只是因为慢的（失败多的）接口用得多了，各接口都和自己平时一样。都不算变差
	Daily bool `json:"daily"`
	Mix   bool `json:"mix"`
}

// ReleaseWindow 一段时间的服务统计；Requests 为 0 时其余为 0（那段时间没有请求）
type ReleaseWindow struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Partial 发布后还不到 SideMinutes：只算到现在
	Partial bool `json:"partial"`
	// Requests 收到的个数：够不够比按它。EstimatedRequests 应用只送来一部分链路时估计一共几个，全送的没有这一项；页面有它就显示它
	Requests          int64   `json:"requests"`
	EstimatedRequests int64   `json:"estimatedRequests,omitempty"`
	ErrorPct          float64 `json:"errorPct"` // 0–100
	P50Ms             float64 `json:"p50Ms"`    // 以前存下的没有这一项，为 0
	P95Ms             float64 `json:"p95Ms"`
	P99Ms             float64 `json:"p99Ms"`
	// Failed 失败了几个（主控内部用：两段相减得出换版那几分钟的，不随接口给、不存）
	Failed int64 `json:"-"`
}
