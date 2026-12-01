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
}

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
	Unit  string   `json:"unit"` // ms / percent / rps；Value 为 null 时为空串
	Text  string   `json:"text"`
	Tone  Tone     `json:"tone"`
}

// EvidenceWhy 一句判断：规则生成（source = rules）；C4 有调查结果时改用调查里的那条（source = investigation）
type EvidenceWhy struct {
	Tone   Tone   `json:"tone"`
	Phrase Phrase `json:"phrase"`
	Source string `json:"source"`
}
