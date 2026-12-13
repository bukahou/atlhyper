package aiops_test

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 交给模型的原因码：K8s 自己的原因名原样，AtlHyper 自己的码写「说法（原码）」；给人的说法不变（阳性对照）
func TestReasonForModel_KeepsK8sNamesAndExplainsOwnCodes(t *testing.T) {
	own := map[string]bool{"RecentCrash": true, "NotReady": true, aiops.ReasonPodTerminating: true}
	for code, human := range aiops.ContainerReasonWords() {
		for _, signal := range []string{aiops.SignalContainerCrash, aiops.SignalNotReady} {
			want := code
			if own[code] {
				want = human + "（" + code + "）"
			}
			if got := aiops.ReasonForModel(signal, code); got != want {
				t.Errorf("ReasonForModel(%s, %s) = %q，应为 %q", signal, code, got, want)
			}
			if got := aiops.ReasonWords(signal, code); got != human {
				t.Errorf("给人的说法变了：%s %s → %q", signal, code, got)
			}
			if got := aiops.IsOwnReasonCode(signal, code); got != own[code] {
				t.Errorf("IsOwnReasonCode(%s, %s) = %v", signal, code, got)
			}
		}
	}
	cases := []struct{ signal, code, model, human string }{
		{aiops.SignalJobFailed, "BackoffLimitExceeded", "BackoffLimitExceeded", "重试次数用完"},
		{aiops.SignalJobFailed, "DeadlineExceeded", "DeadlineExceeded", "超过运行期限"},
		{aiops.SignalNodeDown, "not_ready", "不就绪（not_ready）", "不就绪"},
		{aiops.SignalNodeDown, "rebooted", "重启过（rebooted）", "重启过"},
		{aiops.SignalWorkloadUnavailable, "50", "50%", "50%"},
		{aiops.SignalK8sEvent, "FailedMount", "FailedMount", "FailedMount"},
		// 码表里没登记的 K8s 原因：给模型原样（给人写「其他原因」）
		{aiops.SignalContainerCrash, "SomethingNew", "SomethingNew", "其他原因"},
		// 自己的码表里没登记的：说法写「其他原因」并带上原码
		{aiops.SignalNodeDown, "unknown_state", "其他原因（unknown_state）", "其他原因"},
		{aiops.SignalContainerCrash, "", "", ""},
	}
	for _, c := range cases {
		if got := aiops.ReasonForModel(c.signal, c.code); got != c.model {
			t.Errorf("ReasonForModel(%s, %s) = %q，应为 %q", c.signal, c.code, got, c.model)
		}
		if got := aiops.ReasonWords(c.signal, c.code); got != c.human {
			t.Errorf("ReasonWords(%s, %s) = %q，应为 %q", c.signal, c.code, got, c.human)
		}
	}
	// 阳性对照：给人的问题说法逐字不变
	if got := aiops.ProblemLabel(aiops.SignalContainerCrash, "RecentCrash"); got != "容器异常（刚崩溃过，已重启）" {
		t.Errorf("ProblemLabel 变了：%q", got)
	}
}
