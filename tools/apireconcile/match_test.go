package main

import "testing"

func TestMatchScore_Cases(t *testing.T) {
	cases := []struct {
		name      string
		web       string
		route     string
		wantOK    bool
		wantScore int
	}{
		{"字面完全相同", "/api/v2/pods", "/api/v2/pods", true, 12},
		{"{} 对路由参数", "/api/v2/incidents/{}", "/api/v2/incidents/{id}", true, 15},
		{"{} 对路由字面段：对得上但分低", "/api/v2/incidents/{}", "/api/v2/incidents/stats", true, 12},
		{"字面对路由参数", "/api/v2/incidents/abc", "/api/v2/incidents/{id}", true, 13},
		{"字面不同", "/api/v2/pods", "/api/v2/nodes", false, 0},
		{"段数不同", "/api/v2/incidents/{}/chain", "/api/v2/incidents/{id}", false, 0},
		{"部分字面对字面：对得上", "/api/v2/insights/slo{}", "/api/v2/insights/slo.domain", true, 13},
		{"部分字面对字面：对不上", "/api/v2/insights/x{}", "/api/v2/insights/slo", false, 0},
		{"部分字面里的正则字符按字面", "/api/v2/a.{}", "/api/v2/abc", false, 0},
		{"空段不算对上路由参数", "/api/v2/incidents/", "/api/v2/incidents/{id}", false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			score, ok := matchScore(c.web, c.route)
			if ok != c.wantOK || (ok && score != c.wantScore) {
				t.Errorf("matchScore(%q, %q) = %d, %v；想要 %d, %v", c.web, c.route, score, ok, c.wantScore, c.wantOK)
			}
		})
	}
}
