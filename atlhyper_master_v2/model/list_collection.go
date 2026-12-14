// atlhyper_master_v2/model/list_collection.go
// 资源列表里「这一类这一轮采没采到」（各类列表、交给模型的清单同一个结构）
package model

// ListCollection 一类资源这一轮的采集情况。列表为空时据它分「集群里没有」与「没采到」，⛔ 不从说法里猜。
// 取值与判断在 model_v3/cluster（CollectionOf），这里只是对外的形状
type ListCollection struct {
	// State collected 这一轮采到 / reused 沿用上次采到的 / not_collected 没采到、也没有可沿用的（空不代表没有）
	State string `json:"state"`
	// LastSuccessAt 这一类最后一次采到的时刻（UTC RFC 3339，秒）；不知道或从没采到过为 null
	LastSuccessAt *string `json:"lastSuccessAt"`
	// Reason no_permission Agent 没有读权限 / agent_silent Agent 太久没上报 / not_reported 这个 Agent 不报这一类；不知道为 null
	Reason *string `json:"reason"`
}
