package aiops_test

import (
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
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

// 页面与通知的同一组叫法是同一份：三种语言逐条相同，一条不多、一条不少
func TestWords_SameAsPageWording(t *testing.T) {
	suffix := map[wording.Language]string{wording.Chinese: "Zh", wording.Japanese: "Ja", wording.English: "En"}
	for _, x := range []struct {
		file, name string
		words      func(w *wording.Words) map[string]string
	}{
		{"pod-reasons.ts", "podReasons", func(w *wording.Words) map[string]string { return w.ContainerReasons }},
		{"rollout-reasons.ts", "rolloutReasons", func(w *wording.Words) map[string]string { return w.RolloutReasons }},
		{"platform-reasons.ts", "platformReasons", func(w *wording.Words) map[string]string { return w.PlatformReasons }},
		{"worse-than-usual.ts", "usualReasons", func(w *wording.Words) map[string]string { return w.UsualReasons }},
		{"incident-signals.ts", "signalName", func(w *wording.Words) map[string]string { return w.Signals }},
		{"plan-change-kinds.ts", "planChangeKinds", func(w *wording.Words) map[string]string { return w.PlanChanges }},
	} {
		raw, err := os.ReadFile("../../../atlhyper_web/src/i18n/locales/" + x.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, lang := range wording.Languages() {
			page, backend := tsRecord(t, string(raw), x.name+suffix[lang]), x.words(&wording.Of(lang).Words)
			if !maps.Equal(page, backend) {
				t.Errorf("%s（%s）与后端不一样：\n页面 %v\n后端 %v", x.name, lang, page, backend)
			}
		}
	}
}

// 后端给的每个码都有说法：检测的容器原因、发布卡住停在哪一步、集群底层、持续变差
func TestReasonWords_EveryBackendCode(t *testing.T) {
	codes := map[string][]string{
		aiops.SignalContainerCrash: detectorCodes(),
		aiops.SignalRolloutStuck:   {aiops.RolloutImagePull, aiops.RolloutCrashing, aiops.RolloutCannotStart, aiops.RolloutUnschedulable, aiops.RolloutNotReady, aiops.RolloutNoPods, aiops.RolloutStarting},
		aiops.SignalPodNetwork: {aiops.PlatformPodsUnreachable, aiops.PlatformNodeIsolated, aiops.PlatformWriteSlow, aiops.PlatformWriteStalled, aiops.PlatformEtcdFailed, aiops.PlatformEtcdSlow,
			aiops.PlatformAPIUnreachable, aiops.PlatformAPIUnhealthy, aiops.PlatformDNSOnePod, aiops.PlatformDNSAll, aiops.PlatformDNSSlow, aiops.PlatformDNSService, aiops.PlatformDNSOnBadNode, aiops.PlatformAPIBeyondBreak,
			aiops.PlatformDatastoreFailed, aiops.PlatformDatastoreSlow, aiops.PlatformAPINotDatastore},
		aiops.SignalRequestDrop: {aiops.ReasonAboveUsual, aiops.ReasonNoRequests, aiops.ReasonFewRequests},
	}
	for _, lang := range wording.Languages() {
		c := wording.Of(lang)
		for signal, list := range codes {
			for _, code := range list {
				if words := aiops.ReasonWordsIn(c, signal, code); words == "" || words == c.Words.OtherReason {
					t.Errorf("%s：%s 的 %s 没有说法", lang, signal, code)
				}
			}
		}
	}
}

var tsEntry = regexp.MustCompile(`^\s*([A-Za-z0-9_]+):\s*"([^"]*)",?\s*$`)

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
