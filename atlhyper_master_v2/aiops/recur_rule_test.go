package aiops

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// 再出问题算不算同一起：告警条件 / 自带检测开的、风险状态机开的升级到过「事件中」的，恢复后稳定够久另开；只到过警告的一直并在这一起
func TestRecurRule(t *testing.T) {
	escalated := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		inc  Incident
		want string
	}{
		{"告警条件开的", Incident{Source: database.IncidentSourceCondition, EscalatedAt: &escalated}, RecurRuleReopen},
		{"自带检测开的", Incident{Source: database.IncidentSourceDetector, EscalatedAt: &escalated}, RecurRuleReopen},
		{"条件开的、库里没记升级时刻（旧数据）也按条件的规则", Incident{Source: database.IncidentSourceCondition}, RecurRuleReopen},
		{"状态机开的、升级到过事件中", Incident{Source: database.IncidentSourceDetected, EscalatedAt: &escalated}, RecurRuleReopen},
		{"状态机开的、只到过警告", Incident{Source: database.IncidentSourceDetected}, RecurRuleSame},
		{"计划内的中断", Incident{Source: database.IncidentSourceDetector, EscalatedAt: &escalated, Expected: &IncidentExpected{Kind: ExpectedKindRollout}}, RecurRuleExpected},
		{"计划内的中断、只到过警告", Incident{Source: database.IncidentSourceDetected, Expected: &IncidentExpected{Kind: ExpectedKindRollout}}, RecurRuleExpected},
		{"计划内的中断转成了正常故障", Incident{Source: database.IncidentSourceDetector, EscalatedAt: &escalated, Expected: &IncidentExpected{Kind: ExpectedKindRollout, OverdueAt: &escalated}}, RecurRuleReopen},
	}
	for _, c := range cases {
		if got := c.inc.RecurRule(); got != c.want {
			t.Errorf("%s：%s，要 %s", c.name, got, c.want)
		}
	}
}
