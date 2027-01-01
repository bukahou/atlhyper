package notifier

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// 节点连不上了的那一条里带一句它的监控也断了（不另发）；重启过、别的问题不带
func TestNodeDown_SaysItsMonitoringIsGoneToo(t *testing.T) {
	for reason, want := range map[string]bool{nodedown.ReasonNotReady: true, nodedown.ReasonRebooted: false} {
		f := alert.SummaryFacts{Code: alert.SummaryEscalated, Problem: &aiops.IncidentProblem{Signal: aiops.SignalNodeDown, Reason: reason}}
		if got := f.More(wording.Of(wording.Chinese)); strings.Contains(got, "读数和容器日志也看不到") != want {
			t.Errorf("%s：%q", reason, got)
		}
	}
}
