package pipeline

import (
	"testing"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 先说过一个接口慢、现在整个服务都慢了：数比那个接口的小，也是新的情况；反过来只剩那个接口还慢的不是
func TestHasNews_FromOneEndpointToWholeService(t *testing.T) {
	num := func(v float64) *float64 { return &v }
	facts := func(u aiops.WorseThanUsual) *alert.SummaryFacts {
		return &alert.SummaryFacts{Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Usual: &u}}
	}
	one := facts(aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: num(6000), OnlyOperation: true, Operation: &aiops.WorseOperation{Name: "POST /login"}})
	whole := facts(aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: num(900)})
	if !hasNews(one, whole) {
		t.Error("整个服务也慢了：是新的情况")
	}
	if hasNews(whole, facts(aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: num(950)})) || hasNews(one, one) {
		t.Error("没有更坏的不算")
	}
}
