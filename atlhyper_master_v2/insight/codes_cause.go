package insight

// 调查的原因分直接原因与根本原因两栏之后的句子（大模型写的话，只给有 ai.analyze 的人）
const (
	CodeBriefIncidentRootCause    = "brief.incident_root_cause"    // {statement}：查清了的根本原因
	CodeBriefIncidentDirectCause  = "brief.incident_direct_cause"  // {statement}：查清了的直接原因，根本原因还不确定
	CodeBriefIncidentCauseLikely  = "brief.incident_cause_likely"  // {statement}：没查清，最可能的那一句
	CodeBriefIncidentCauseGap     = "brief.incident_cause_gap"     // {gap}：没查清，也说不出最可能的：还差什么
	CodeBriefIncidentCauseEarlier = "brief.incident_cause_earlier" // {at}：接在上面几句前面：说的是上一轮（几点）的结论，这一轮还没有
	CodeWhyInvestigationDirect    = "why.investigation_direct"     // {statement, pct}：调查查清的直接原因就在它（pct 对直接原因的把握）
)
