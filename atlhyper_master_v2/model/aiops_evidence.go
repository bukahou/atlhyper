// atlhyper_master_v2/model/aiops_evidence.go
// 故障链一环的证据（GET /api/v2/aiops/incidents/{id}/evidence?lane=）：几节原始证据 + 一句「为什么说是它 / 为什么排除它」
package model

import "errors"

// ErrLaneNotFound 这起事件的故障链里没有这一环
var ErrLaneNotFound = errors.New("故障链里没有这一环")

// 证据节的种类
const (
	EvidenceKindList = "list" // 一条条（K8s 事件、有问题的 Pod）
	EvidenceKindKV   = "kv"   // 名称 → 值（内存上限、节点状况、服务现在的数）
)

// LaneEvidence 一环的证据
type LaneEvidence struct {
	LaneKey  string            `json:"laneKey"`
	Sections []EvidenceSection `json:"sections"`
	// Why 为什么说是它 / 为什么排除它；没有可说的为 null
	Why *EvidenceWhy `json:"why"`
}

// EvidenceSection 一节证据：list 用 Items，kv 用 Rows，另一个为空数组
type EvidenceSection struct {
	Kind  string         `json:"kind"`
	Title Phrase         `json:"title"`
	Items []EvidenceItem `json:"items"`
	Rows  []EvidenceRow  `json:"rows"`
	// Locked 调用人没有看这一节的权限：只给标题与要的权限，Items / Rows 为空
	Locked bool `json:"locked"`
	// Permission 锁住时要的权限；没锁为空串
	Permission string `json:"permission"`
}

// 证据里按权限裁剪的几类内容要的权限（与网关的权限名同一份，见 gateway 的对照测试）
const (
	EvidencePermInvestigation = "ai.analyze"    // 「为什么」用调查结论（大模型写的话）
	EvidencePermLogs          = "logs.read"     // 依赖一环：同一时刻的日志正文
	EvidencePermProfiles      = "profiles.read" // 运行时一环：最近一次剖析（函数名）
)

// EvidenceAccess 调用人的权限（网关给）：查询层据此决定取不取、给不给内容级的节。Can 为 nil 时一律没有
type EvidenceAccess struct {
	Can func(permission string) bool
}

// Allowed 有没有这项权限
func (a EvidenceAccess) Allowed(permission string) bool { return a.Can != nil && a.Can(permission) }

// EvidenceItem list 里的一条
type EvidenceItem struct {
	Tone Tone    `json:"tone"`
	Text Phrase  `json:"text"`
	Sub  *Phrase `json:"sub"`
}

// EvidenceRow kv 里的一行：数值带单位（前端只管写法），或 K8s 原样的文字（512Mi、OOMKilled、True）
type EvidenceRow struct {
	Label Phrase   `json:"label"`
	Value *float64 `json:"value"`
	Unit  string   `json:"unit"` // ms / percent / rps / count / bytes；Value 为 null 时为空串
	Text  string   `json:"text"`
	Tone  Tone     `json:"tone"`
}

// EvidenceWhy 一句判断：规则生成（source = rules）；C4 有调查结果时改用调查里的那条（source = investigation）
type EvidenceWhy struct {
	Tone   Tone   `json:"tone"`
	Phrase Phrase `json:"phrase"`
	Source string `json:"source"`
}
