package aiops_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/baseline"
)

// detectorCodes 检测会给的容器原因码：容器异常检测的全部原因与 Pod 正在被删除
func detectorCodes() []string {
	return append(append([]string{}, baseline.ContainerAnomalyReasons...), aiops.ReasonPodTerminating)
}

// 每个检测给的原因码经同一个映射写成话：问题的说法（通知标题、升级那句）里不出现原码，也不落到「其他原因」
func TestReasonWords_EveryDetectorCode(t *testing.T) {
	for _, code := range detectorCodes() {
		words := aiops.ReasonWords(aiops.SignalContainerCrash, code)
		if words == "" || strings.Contains(words, code) || words == aiops.ReasonWords(aiops.SignalContainerCrash, "SomethingNew") {
			t.Errorf("%s 没有说法：%q", code, words)
		}
		for _, signal := range []string{aiops.SignalContainerCrash, aiops.SignalNotReady} {
			if got := aiops.ProblemLabel(signal, code); strings.Contains(got, code) {
				t.Errorf("ProblemLabel(%s, %s) 露出原码：%q", signal, code, got)
			}
		}
	}
	// 阳性对照：已登记的说法不变
	if got := aiops.ProblemLabel(aiops.SignalContainerCrash, "CrashLoopBackOff"); got != "容器异常（反复被终止）" {
		t.Errorf("已登记的说法变了：%q", got)
	}
}

// 页面的原因说法（前端 pod-reasons.ts，中日文）与这里是同一份：中文逐条相同，日文键相同；检测给的每个码两边都有
func TestReasonWords_SameAsPageWording(t *testing.T) {
	raw, err := os.ReadFile("../../atlhyper_web/src/i18n/locales/pod-reasons.ts")
	if err != nil {
		t.Fatal(err)
	}
	zh, ja := tsRecord(t, string(raw), "podReasonsZh"), tsRecord(t, string(raw), "podReasonsJa")
	backend := aiops.ContainerReasonWords()
	if len(zh) != len(backend) {
		t.Errorf("条数不同：页面 %d、通知 %d", len(zh), len(backend))
	}
	for code, words := range backend {
		if zh[code] != words {
			t.Errorf("%s：页面「%s」、通知「%s」", code, zh[code], words)
		}
		if ja[code] == "" {
			t.Errorf("%s：日文没有说法", code)
		}
	}
	for _, code := range detectorCodes() {
		if zh[code] == "" || ja[code] == "" {
			t.Errorf("检测给的 %s 页面没有说法", code)
		}
	}
}

// 发布卡住的原因：页面的中文与后端逐条相同，日文、英文一条不少
func TestRolloutReasonWords_SameAsPageWording(t *testing.T) {
	raw, err := os.ReadFile("../../atlhyper_web/src/i18n/locales/rollout-reasons.ts")
	if err != nil {
		t.Fatal(err)
	}
	zh, ja, en := tsRecord(t, string(raw), "rolloutReasonsZh"), tsRecord(t, string(raw), "rolloutReasonsJa"), tsRecord(t, string(raw), "rolloutReasonsEn")
	codes := []string{aiops.RolloutImagePull, aiops.RolloutCrashing, aiops.RolloutCannotStart, aiops.RolloutUnschedulable, aiops.RolloutNotReady, aiops.RolloutNoPods, aiops.RolloutStarting}
	if len(zh) != len(codes) || len(ja) != len(codes) || len(en) != len(codes) {
		t.Errorf("条数不同：后端 %d、中文 %d、日文 %d、英文 %d", len(codes), len(zh), len(ja), len(en))
	}
	for _, code := range codes {
		if words := aiops.ReasonWords(aiops.SignalRolloutStuck, code); zh[code] != words || ja[code] == "" || en[code] == "" {
			t.Errorf("%s：页面「%s」「%s」「%s」、后端「%s」", code, zh[code], ja[code], en[code], words)
		}
	}
}

// 集群底层各项的原因说法也与页面同一份（platform-reasons.ts）
func TestPlatformReasonWords_SameAsPageWording(t *testing.T) {
	raw, err := os.ReadFile("../../atlhyper_web/src/i18n/locales/platform-reasons.ts")
	if err != nil {
		t.Fatal(err)
	}
	zh, ja := tsRecord(t, string(raw), "platformReasonsZh"), tsRecord(t, string(raw), "platformReasonsJa")
	codes := []string{aiops.PlatformPodsUnreachable, aiops.PlatformNodeIsolated, aiops.PlatformWriteSlow, aiops.PlatformWriteStalled, aiops.PlatformEtcdFailed, aiops.PlatformEtcdSlow,
		aiops.PlatformAPIUnreachable, aiops.PlatformAPIUnhealthy, aiops.PlatformDNSOnePod, aiops.PlatformDNSAll, aiops.PlatformDNSSlow, aiops.PlatformDNSService, aiops.PlatformDNSOnBadNode, aiops.PlatformAPIBeyondBreak}
	if len(zh) != len(codes) || len(ja) != len(codes) {
		t.Errorf("条数不同：后端 %d、中文 %d、日文 %d", len(codes), len(zh), len(ja))
	}
	for _, code := range codes {
		if words := aiops.ReasonWords(aiops.SignalPodNetwork, code); zh[code] != words || ja[code] == "" {
			t.Errorf("%s：页面「%s」「%s」、后端「%s」", code, zh[code], ja[code], words)
		}
	}
}

// 「持续变差」的原因说法也与页面同一份（worse-than-usual.ts）
func TestUsualReasonWords_SameAsPageWording(t *testing.T) {
	raw, err := os.ReadFile("../../atlhyper_web/src/i18n/locales/worse-than-usual.ts")
	if err != nil {
		t.Fatal(err)
	}
	zh, ja, en := tsRecord(t, string(raw), "usualReasonsZh"), tsRecord(t, string(raw), "usualReasonsJa"), tsRecord(t, string(raw), "usualReasonsEn")
	for _, code := range []string{aiops.ReasonAboveUsual, aiops.ReasonNoRequests, aiops.ReasonFewRequests} {
		if words := aiops.ReasonWords(aiops.SignalRequestDrop, code); zh[code] != words || ja[code] == "" || en[code] == "" {
			t.Errorf("%s：页面「%s」「%s」「%s」、后端「%s」", code, zh[code], ja[code], en[code], words)
		}
	}
}

var tsEntry = regexp.MustCompile(`^\s*([A-Za-z_]+):\s*"([^"]*)",?\s*$`)

// tsRecord 读语言文件里一个 Record<string, string> 常量的各条（每行一条）
func tsRecord(t *testing.T, src, name string) map[string]string {
	t.Helper()
	start := strings.Index(src, "export const "+name)
	if start < 0 {
		t.Fatalf("找不到 %s", name)
	}
	body := src[start:]
	body = body[:strings.Index(body, "};")]
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		if m := tsEntry.FindStringSubmatch(line); m != nil {
			out[m[1]] = m[2]
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s 一条也没读到", name)
	}
	return out
}
