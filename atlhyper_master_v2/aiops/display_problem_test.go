package aiops

import "testing"

func TestProblemLabel(t *testing.T) {
	for _, c := range []struct{ signal, reason, want string }{
		{SignalContainerCrash, "OOMKilled", "容器异常（内存超限被终止）"},
		{SignalContainerCrash, "CrashLoopBackOff", "容器异常（反复被终止）"},
		{SignalContainerCrash, "SomethingNew", "容器异常（SomethingNew）"},
		{SignalContainerCrash, ReasonPodTerminating, "容器异常（Pod 正在被删除）"},
		{SignalNotReady, ReasonPodTerminating, "容器未就绪（Pod 正在被删除）"},
		{SignalNotReady, "", "容器未就绪"},
		{SignalWorkloadUnavailable, "100", "工作负载不可用（100%）"},
		{SignalJobFailed, "BackoffLimitExceeded", "Job 失败（重试次数用完）"},
		{SignalAPMErrors, "", "链路错误率升高"},
		{"unknown_signal", "", "其他指标异常"},
	} {
		if got := ProblemLabel(c.signal, c.reason); got != c.want {
			t.Errorf("ProblemLabel(%q, %q) = %q，want %q", c.signal, c.reason, got, c.want)
		}
	}
}
