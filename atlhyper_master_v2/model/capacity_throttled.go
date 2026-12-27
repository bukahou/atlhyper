package model

// ThrottledRanking 整个集群里 CPU 被限流的容器，占得最多的在前
type ThrottledRanking struct {
	// ComputedAt 几点算的（几小时算一次，看的是那之前的一天）；还没算过为空串
	ComputedAt string `json:"computedAt"`
	// Items 最多 ThrottledRankingKept 个；Total 一共几个容器被限过
	Items []ThrottledContainer `json:"items"`
	Total int                  `json:"total"`
}

// ThrottledRankingKept 排名里留几个
const ThrottledRankingKept = 50

// ThrottledContainer 一个工作负载里的一个容器：CPU 用完了上限那一份、停下来等的时间段占多少
type ThrottledContainer struct {
	Workload  CapacityWorkload `json:"workload"`
	Container string           `json:"container"`
	Limit     string           `json:"limit"` // 现在的 CPU 上限，如 200m
	// Pct 有活干的时间段里有百分之几被限过，几个 Pod 取最厉害的那个（Pod）；Minutes 那个 Pod 被限过的时间段合起来几分钟
	Pct     float64 `json:"pct"`
	Minutes float64 `json:"minutes"`
	Pod     string  `json:"pod"`
}
