package command

import "testing"

func TestTraceProblem_Validate(t *testing.T) {
	line := []TraceSlowLine{{Service: "checkout", Namespace: "shop", Ms: 300}}
	for name, c := range map[string]struct {
		p  QueryTracesParams
		ok bool
	}{
		"出错的":        {QueryTracesParams{TraceProblemParams: TraceProblemParams{Problem: TraceProblemFailed}}, true},
		"慢的":         {QueryTracesParams{TraceProblemParams: TraceProblemParams{Problem: TraceProblemSlow, SlowOver: line}}, true},
		"慢的没给线":      {QueryTracesParams{TraceProblemParams: TraceProblemParams{Problem: TraceProblemSlow}}, false},
		"只给线":        {QueryTracesParams{TraceProblemParams: TraceProblemParams{SlowOver: line}}, false},
		"不认识的":       {QueryTracesParams{TraceProblemParams: TraceProblemParams{Problem: "x"}}, false},
		"别的子动作":      {QueryTracesParams{SubAction: TraceListServices, TraceProblemParams: TraceProblemParams{Problem: TraceProblemFailed}}, false},
		"线是 0":       {QueryTracesParams{TraceProblemParams: TraceProblemParams{Problem: TraceProblemSlow, SlowOver: []TraceSlowLine{{Service: "a"}}}}, false},
		"对照：什么都没给的列表": {QueryTracesParams{}, true},
	} {
		c.p.TimeWindow = TimeWindow{Since: "15m"}
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s：%v", name, err)
		}
	}
}
