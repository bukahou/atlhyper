package investigation

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 说的「全部还是一部分」与程序数出来的比例对不上就退回，写明实际是几成；不知道几成的不核对
func TestReportTool_FailureExtent(t *testing.T) {
	slow := &database.AIOpsIncident{ID: "inc-2", HappenedJSON: aiops.HappenedRecord{Latest: &aiops.Happened{Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency,
		Level: &aiops.SignalLevel{Unit: aiops.UsualP99Ms, Now: 900}}}}.JSON()}
	for _, c := range []struct {
		name string
		inc  *database.AIOpsIncident
		said string
		back string // 退回时要写的话；空 = 收下
	}{
		{"六成失败说成每个都失败", reporttest.FailingIncident(61), extentAll, "61% 的请求失败，是一部分"},
		{"六成失败说成一部分", reporttest.FailingIncident(61), extentSome, ""},
		{"六成失败说成没有失败", reporttest.FailingIncident(61), extentNone, "61% 的请求失败"},
		{"全都失败说成一部分", reporttest.FailingIncident(100), extentSome, "几乎每个都失败"},
		{"全都失败", reporttest.FailingIncident(100), extentAll, ""},
		{"不到一成的写到一位小数", reporttest.FailingIncident(3.24), extentAll, "3.2% 的请求失败"},
		{"说的是变慢，不核对", slow, extentAll, ""},
		{"以前的事件没有记下", &database.AIOpsIncident{ID: "inc-3"}, extentAll, ""},
	} {
		box := &reportBox{failing: failingPercentOf(c.inc)}
		_, err := newReportTool(box, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(strings.Replace(reporttest.GoodReport, `"failureExtent": "none"`, `"failureExtent": "`+c.said+`"`, 1)))
		issues := toolkit.Issues(err)
		switch {
		case c.back == "" && (err != nil || box.take() == nil):
			t.Errorf("%s：该收下，%v", c.name, err)
		case c.back != "" && (len(issues) != 1 || issues[0].Field != fieldFailureExtent || !strings.Contains(issues[0].Detail, c.back) || box.take() != nil):
			t.Errorf("%s：该退回并写明「%s」：%+v", c.name, c.back, issues)
		}
	}
	if _, err := newReportTool(&reportBox{}, "", nil, reportCode{}).Call(context.Background(), "c1", allowAll, []byte(strings.Replace(reporttest.GoodReport, `"failureExtent": "none"`, `"failureExtent": "每次"`, 1))); err == nil {
		t.Error("只收三种写法")
	}
}
