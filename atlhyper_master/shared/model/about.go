// atlhyper_master_v2/model/about.go
// 设置 · 关于：各组件的版本与状态
package model

// AboutResponse GET /api/v2/about
type AboutResponse struct {
	Master        AboutMaster      `json:"master"`
	SchemaVersion int64            `json:"schemaVersion"` // 数据库表结构版本（迁移编号）
	Agents        []AboutAgent     `json:"agents"`        // 按集群编号排序
	Components    []AboutComponent `json:"components"`    // 各部分现在的状态，按 master → agent → telemetry → llm
}

type AboutMaster struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	StartedAt string `json:"startedAt"` // RFC 3339（UTC）
}

type AboutAgent struct {
	ClusterID string `json:"clusterId"`
	Version   string `json:"version"`  // 旧版 Agent 不报时为 unknown
	Status    string `json:"status"`   // online / offline
	LastSeen  string `json:"lastSeen"` // RFC 3339（UTC）
}

// AboutComponent 一个部分的状态。说明用代码 + 参数，前端按代码出中日文
type AboutComponent struct {
	Key    string      `json:"key"`   // master / agent:<集群> / telemetry:<集群> / llm
	State  string      `json:"state"` // ok / warn / down / unknown
	Detail AboutDetail `json:"detail"`
}

type AboutDetail struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params"`
}

// 状态取值
const (
	ComponentOK      = "ok"
	ComponentWarn    = "warn"
	ComponentDown    = "down"
	ComponentUnknown = "unknown"
)
