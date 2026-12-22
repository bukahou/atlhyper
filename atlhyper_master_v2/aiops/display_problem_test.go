package aiops

import "testing"

func TestProblemLabel(t *testing.T) {
	for _, c := range []struct{ signal, reason, want string }{
		{SignalContainerCrash, "OOMKilled", "容器异常（内存超限被终止）"},
		{SignalContainerCrash, "CrashLoopBackOff", "容器异常（反复被终止）"},
		{SignalContainerCrash, "SomethingNew", "容器异常（其他原因）"},
		{SignalNotReady, "SomethingNew", "容器未就绪（其他原因）"},
		{SignalJobFailed, "SomethingNew", "Job 失败（其他原因）"},
		{SignalNodeDown, "something_new", "节点不就绪 / 重启（其他原因）"},
		{SignalContainerCrash, "RecentCrash", "容器异常（刚崩溃过，已重启）"},
		{SignalContainerCrash, "NotReady", "容器异常（没就绪）"},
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
