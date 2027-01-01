package aiops

import "testing"

// 只靠一个弱信号撑着：弱信号只有一条、去掉它之后的风险为 0；有两条弱信号、有别的信号（含传过来的）、没有弱信号的都不算
func TestOnlyOneWeakSignal(t *testing.T) {
	for name, tc := range map[string]struct {
		ev   *SubjectEvidence
		want bool
	}{
		"一条弱信号":        {&SubjectEvidence{LowTraffic: &LowTrafficEvidence{Signals: 1}}, true},
		"两条弱信号":        {&SubjectEvidence{LowTraffic: &LowTrafficEvidence{Signals: 2}}, false},
		"还有别的信号":       {&SubjectEvidence{LowTraffic: &LowTrafficEvidence{Signals: 1, OtherRFinal: 0.05}}, false},
		"没有弱信号（硬信号）":   {&SubjectEvidence{FreshRFinal: 0.6}, false},
		"证据全部是新的、没挂依据": {nil, false},
	} {
		r := &SubjectRisk{SubjectKey: "shop/service/checkout", RFinal: 0.5, Evidence: tc.ev}
		if got := r.OnlyOneWeakSignal(); got != tc.want {
			t.Errorf("%s：%v，应为 %v", name, got, tc.want)
		}
	}
}
