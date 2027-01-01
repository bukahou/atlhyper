// atlhyper_master_v2/model/aiops_investigation_cause.go
// 调查结论里的原因：直接原因与根本原因各一栏，各有各的把握，各自可以没查清
package model

// InvestigationCause 一样原因（直接的或根本的）
type InvestigationCause struct {
	Statement string `json:"statement" jsonschema:"一句话；没查清时写最可能的，说不出就交空串，不要编"`
	// EntityKey 这一样所在的实体；对不上为空串
	EntityKey  string  `json:"entityKey" jsonschema:"所在实体的键 namespace/type/name（对不上交空串；只填在这里，不写进 statement）"`
	Confidence float64 `json:"confidence" jsonschema:"对这一样的把握，0 到 1 之间的小数"`
	// Clear 查清了没有：⛔ 不由模型填，收下报告时由后端按把握定（InvestigationWhyMinConfidence），随报告存下
	Clear bool `json:"clear"`
}

// InvestigationCauses 直接原因与根本原因
type InvestigationCauses struct {
	Direct InvestigationCause `json:"direct" jsonschema:"直接原因：是什么直接让它出问题的（如容器内存超限被终止、某个查询变慢）"`
	Root   InvestigationCause `json:"root" jsonschema:"根本原因：为什么会有这个直接原因（如哪次改动、哪个配置、哪处代码）；没查清是正常结果，不要把直接原因换个说法再写一遍"`
	// Gap 没查清的那一样（或两样）还差什么才能定；都查清了为空串
	Gap string `json:"gap" jsonschema:"两样里有没查清的必填：还差什么才能定（哪个对象的什么数据、哪个可能没验证）；都查清了交空串"`
}

// MarkClear 按把握定两样各查清了没有
func (c *InvestigationCauses) MarkClear() {
	c.Direct.Clear = c.Direct.Confidence >= InvestigationWhyMinConfidence
	c.Root.Clear = c.Root.Confidence >= InvestigationWhyMinConfidence
}

// 只放得下一句的地方给的是哪一样（InvestigationLead.Kind）
const (
	CauseKindRoot    = "root"    // 查清了的根本原因
	CauseKindDirect  = "direct"  // 查清了的直接原因，根本原因还不确定
	CauseKindUnclear = "unclear" // 都没查清：最可能的那一句（可能为空，只有还差什么）
)

// InvestigationLead 只放得下一句的地方（总览、以前的调查、错误详情）用的那一句，与它是哪一样
type InvestigationLead struct {
	Kind       string  `json:"kind"`
	Statement  string  `json:"statement"`
	Confidence float64 `json:"confidence"` // 对这一句的把握（0–1）
	Gap        string  `json:"gap"`
}

// Lead 查清了根本原因就给它，没有就给查清了的直接原因，都没有就给最可能的（先直接原因）
func (c *InvestigationCauses) Lead() InvestigationLead {
	pick := func(kind string, x InvestigationCause) InvestigationLead {
		return InvestigationLead{Kind: kind, Statement: x.Statement, Confidence: x.Confidence, Gap: c.Gap}
	}
	switch {
	case c.Root.Clear:
		return pick(CauseKindRoot, c.Root)
	case c.Direct.Clear:
		return pick(CauseKindDirect, c.Direct)
	case c.Direct.Statement == "" && c.Root.Statement != "":
		return pick(CauseKindUnclear, c.Root)
	}
	return pick(CauseKindUnclear, c.Direct)
}

// Conclusion 查完的一次查清了没有：分两栏的按各自查清没有；以前只有一句的按把握到没到 InvestigationWhyMinConfidence（与证据栏「为什么」同一个门槛）；
// 旧的文字报告没有把握这一项，按查清算
func (f InvestigationFindings) Conclusion(structured bool) string {
	switch {
	case !structured:
		return InvestigationStateFound
	case f.Causes != nil:
		switch f.Causes.Lead().Kind {
		case CauseKindRoot:
			return InvestigationStateFound
		case CauseKindDirect:
			return InvestigationStatePartial
		}
		return InvestigationStateUnclear
	case f.Confidence < InvestigationWhyMinConfidence:
		return InvestigationStateUnclear
	}
	return InvestigationStateFound
}
