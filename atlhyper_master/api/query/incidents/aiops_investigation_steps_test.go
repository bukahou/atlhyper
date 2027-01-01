package incidents

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/model"
)

var allSteps = stepView{allow: allowAllPerms, now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}

// 每步给出「看的是什么」（从工具参数里取对象），前端不再只显示工具名
func TestInvestigationSteps_Target(t *testing.T) {
	raw := `[{"round":1,"toolCalls":[
		{"tool":"query_logs","params":"{\"service\":\"checkout\",\"namespace\":\"shop\",\"since\":\"30m\"}","resultSummary":"12 条","access":{"permission":"logs.read","sensitivity":"S1"},"label":"logs"},
		{"tool":"get_entity_detail","params":"{\"entity_key\":\"data/pod/inventory-db-0\"}","resultSummary":"ok","access":{"permission":"aiops.read","sensitivity":"S0"}},
		{"tool":"query_cluster","params":"{\"action\":\"describe\",\"kind\":\"Deployment\",\"namespace\":\"shop\",\"name\":\"api\"}","resultSummary":"ok","access":{"permission":"workload.env.read","sensitivity":"S1"}},
		{"tool":"get_cluster_risk","params":"{}","resultSummary":"ok","access":{"permission":"aiops.read","sensitivity":"S0"}},
		{"tool":"query_slo","params":"not json","resultSummary":"ok","access":{"permission":"slo.read","sensitivity":"S0"}}
	]}]`
	steps, err := investigationSteps(raw, allSteps.now.Add(-time.Hour), allSteps)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"shop/checkout", "data/inventory-db-0", "shop/api", "", ""}
	for i, w := range want {
		if steps[i].Target != w {
			t.Errorf("第 %d 步：%q，要 %q", i, steps[i].Target, w)
		}
		if steps[i].Summary == "" || steps[i].Withheld != nil {
			t.Errorf("第 %d 步有权限、没过期应照给：%+v", i, steps[i])
		}
	}
}

// 调查步骤读回与对话同一份规则：凭据档是占位、看的人没有那项权限是「权限不够」、内容档过了保留期是「已过保留期」；
// 没有 access 的旧记录按没存处理（失败即关）
func TestInvestigationSteps_View(t *testing.T) {
	raw := `[{"round":1,"toolCalls":[
		{"tool":"query_cluster","params":"{}","resultSummary":"","access":{"permission":"pod.logs.read","sensitivity":"S2"},"label":"container_logs","withheld":{"reason":"sensitivity","label":"container_logs"}},
		{"tool":"query_logs","params":"{}","resultSummary":"日志","access":{"permission":"logs.read","sensitivity":"S1"},"label":"logs"},
		{"tool":"get_cluster_risk","params":"{}","resultSummary":"风险","access":{"permission":"aiops.read","sensitivity":"S0"},"label":""},
		{"tool":"legacy","params":"{}","resultSummary":"旧"}
	]}]`
	noLogs := stepView{policy: toolbase.ViewPolicy{ContentRetention: 30 * 24 * time.Hour}, allow: func(p string) bool { return p != "logs.read" }, now: allSteps.now}
	steps, err := investigationSteps(raw, allSteps.now.Add(-time.Hour), noLogs)
	if err != nil {
		t.Fatal(err)
	}
	reasons := []model.AIToolWithheldReason{model.AIToolWithheldSensitivity, model.AIToolWithheldPermission, "", model.AIToolWithheldSensitivity}
	for i, r := range reasons {
		got := steps[i].Withheld
		switch {
		case r == "" && (got != nil || steps[i].Summary != "风险"):
			t.Errorf("第 %d 步应照给：%+v", i, steps[i])
		case r != "" && (got == nil || got.Reason != r || steps[i].Summary != ""):
			t.Errorf("第 %d 步：%+v，want %s", i, steps[i], r)
		}
	}
	if steps[1].Withheld.Permission != "logs.read" || steps[1].Withheld.Label != "logs" {
		t.Errorf("权限不够要说缺哪一项：%+v", steps[1].Withheld)
	}
	expired := stepView{policy: toolbase.ViewPolicy{ContentRetention: 30 * 24 * time.Hour}, allow: allowAllPerms, now: allSteps.now}
	steps, _ = investigationSteps(raw, allSteps.now.Add(-31*24*time.Hour), expired)
	if steps[1].Withheld == nil || steps[1].Withheld.Reason != model.AIToolWithheldExpired || steps[1].Withheld.RetentionDays != 30 || steps[2].Withheld != nil {
		t.Errorf("过了保留期：%+v / %+v", steps[1], steps[2])
	}
}
