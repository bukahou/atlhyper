package investigation

// reportColumns 报告里给人直接看的三列：总结、根因那一段话、建议
type reportColumns struct {
	Summary           string
	RootCauseAnalysis string
	Recommendations   []Recommendation
}

// Recommendation 一条建议
type Recommendation struct {
	Priority int    `json:"priority"`
	Action   string `json:"action"`
	Reason   string `json:"reason"`
	Impact   string `json:"impact"`
}

// reportAsSummary 结构化报告也写进旧的三列（总结、根因分析、建议），旧界面与报告列表照常能看
func reportAsSummary(r *report) reportColumns {
	recs := make([]Recommendation, len(r.Proposals))
	for i, p := range r.Proposals {
		recs[i] = Recommendation{Priority: i + 1, Action: p.Title, Reason: p.Rationale}
	}
	return reportColumns{Summary: r.Summary, RootCauseAnalysis: r.RootCause.Statement, Recommendations: recs}
}
