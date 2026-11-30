// atlhyper_master_v2/model/change.go
// 变更时间线：快照比对发现的变更 + AtlHyper 下发的写指令
package model

import (
	"encoding/json"
	"time"
)

// ChangeListQuery 变更时间线的查询条件（已校验过）
type ChangeListQuery struct {
	ClusterID string
	From      time.Time // 含
	To        time.Time // 不含
	EntityKey string    // namespace/type/name；空 = 不限
	Kinds     []string  // 空 = 不限
	Limit     int
	// WithActor 调用方能不能看到操作人（指令历史的权限）；不能时 actor 置空
	WithActor bool
}

// ChangeListResponse GET /api/v2/changes
type ChangeListResponse struct {
	Items []ChangeItem `json:"items"` // 按时间倒序，最多 limit 条
	Total int64        `json:"total"` // 时间窗内满足条件的总条数（可能多于 items）
}

// ChangeItem 一条变更
type ChangeItem struct {
	ID     string          `json:"id"`
	At     string          `json:"at"` // RFC 3339（UTC）
	Kind   string          `json:"kind"`
	Entity ChangeEntity    `json:"entity"`
	Detail json.RawMessage `json:"detail"` // 前后差别；不含配置内容
	Actor  string          `json:"actor"`  // 操作人；K8s 侧发现的、或调用方无权看时为空
	Source string          `json:"source"` // k8s / atlhyper
}

// ChangeEntity 变更落在哪个对象上
type ChangeEntity struct {
	Key       string `json:"key"` // namespace/type/name（集群级对象用 _cluster 占位）
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}
