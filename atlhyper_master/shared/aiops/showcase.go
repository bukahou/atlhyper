package aiops

// 直接放出来的证据（IncidentDetail.Showcase）
const (
	ShowcaseErrors      = "errors"       // 出的错与样例
	ShowcaseSlowRequest = "slow_request" // 最慢的那条请求，每一段花了多久
	ShowcaseMemory      = "memory"       // 内存走势
	ShowcaseRepeats     = "repeats"      // 以前几次的时刻
)

// showcaseRepeats 同一个对象以前至少出过这么多起，几次的时刻才值得直接看
const showcaseRepeats = 2

// ShowcaseOf 按出的是什么事挑最说明问题的一两块；须在 Similar、Evidence 补完之后调用
func ShowcaseOf(d *IncidentDetail) []string {
	out := []string{}
	for _, e := range d.Evidence {
		if e.Memory != nil {
			out = append(out, ShowcaseMemory)
			break
		}
	}
	if w := d.What; w != nil && len(out) == 0 {
		switch w.Kind {
		case WhatFailing, WhatErrorLogs:
			out = append(out, ShowcaseErrors)
		case WhatSlow:
			out = append(out, ShowcaseSlowRequest)
		}
	}
	if d.Similar != nil && d.Similar.Count >= showcaseRepeats {
		out = append(out, ShowcaseRepeats)
	}
	return out
}
