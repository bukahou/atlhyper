package model

// ServiceReleases GET /api/v2/observe/services/{namespace}/{name}/releases：服务详情图上的发布标记与每次发布前后的对比
type ServiceReleases struct {
	// Workload 服务背后的工作负载（实体键）；认不出时为空串，Releases 为空
	Workload string `json:"workload"`
	// SideMinutes 发布前后各比多长
	SideMinutes int `json:"sideMinutes"`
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

// ReleaseCompare 发布前、后各一段时间的请求量、错误率、P95（按时间窗现查服务统计；只给数，不下「变坏」的结论）
type ReleaseCompare struct {
	Status string         `json:"status"`
	Before *ReleaseWindow `json:"before"`
	After  *ReleaseWindow `json:"after"`
}

// ReleaseWindow 一段时间的服务统计；Requests 为 0 时其余为 0（那段时间没有请求）
type ReleaseWindow struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Partial 发布后还不到 SideMinutes：只算到现在
	Partial  bool    `json:"partial"`
	Requests int64   `json:"requests"`
	ErrorPct float64 `json:"errorPct"` // 0–100
	P95Ms    float64 `json:"p95Ms"`
}
