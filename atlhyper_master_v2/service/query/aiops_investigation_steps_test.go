package query

import "testing"

// 每步给出「看的是什么」（从工具参数里取对象），前端不再只显示工具名
func TestInvestigationSteps_Target(t *testing.T) {
	raw := `[{"round":1,"toolCalls":[
		{"tool":"query_logs","params":"{\"service\":\"checkout\",\"namespace\":\"shop\",\"since\":\"30m\"}","resultSummary":"12 条"},
		{"tool":"get_entity_detail","params":"{\"entity_key\":\"data/pod/inventory-db-0\"}","resultSummary":"ok"},
		{"tool":"query_cluster","params":"{\"action\":\"describe\",\"kind\":\"Deployment\",\"namespace\":\"shop\",\"name\":\"api\"}","resultSummary":"ok"},
		{"tool":"get_cluster_risk","params":"{}","resultSummary":"ok"},
		{"tool":"query_slo","params":"not json","resultSummary":"ok"}
	]}]`
	steps, err := investigationSteps(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"shop/checkout", "data/inventory-db-0", "shop/api", "", ""}
	for i, w := range want {
		if steps[i].Target != w {
			t.Errorf("第 %d 步：%q，要 %q", i, steps[i].Target, w)
		}
	}
}
