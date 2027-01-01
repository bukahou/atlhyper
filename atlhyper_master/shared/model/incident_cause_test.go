package model

import "testing"

func TestFirstSentence(t *testing.T) {
	for text, want := range map[string]string{
		"接口一调就崩。它是昨天的提交带上来的。":                          "接口一调就崩",
		"probe.go line 43 panics. It came with 1.2.3.": "probe.go line 43 panics.",
		"only one": "only one",
		"还差什么？再查":  "还差什么？",
		"":         "",
	} {
		if got := FirstSentence(text); got != want {
			t.Errorf("%q → %q，要 %q", text, got, want)
		}
	}
}

func TestCauseOf(t *testing.T) {
	half := InvestigationFindings{Causes: &InvestigationCauses{Direct: InvestigationCause{Statement: "数据库慢了。", Confidence: 0.9}, Root: InvestigationCause{Statement: "表太大", Confidence: 0.3}, Gap: "数据库自己的指标。"}}
	half.Causes.MarkClear()
	if got := CauseOf(half, true); got != (IncidentCause{State: InvestigationStatePartial, Statement: "数据库慢了", Gap: "数据库自己的指标"}) {
		t.Errorf("%+v", got)
	}
	old := InvestigationFindings{RootCause: InvestigationRoot{Statement: "可能是网络"}, Confidence: 0.2, Open: []InvestigationPoint{{Statement: "节点的日志"}}}
	if got := CauseOf(old, true); got != (IncidentCause{State: InvestigationStateUnclear, Statement: "可能是网络", Gap: "节点的日志"}) {
		t.Errorf("%+v", got)
	}
}
