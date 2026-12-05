package changes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

// 变更列表（前端 ui-resources-zh.ts 的 change 一节、plan-change-kinds.ts）与给模型的说法一字不差：
// 两边任何一边改了说法而另一边没改，这里失败
func TestPhrases_SameAsChangeList(t *testing.T) {
	locales := filepath.Join("..", "..", "atlhyper_web", "src", "i18n", "locales")
	resources := readLocale(t, filepath.Join(locales, "ui-resources-zh.ts"))
	changeBlock := between(t, resources, "\n  change: {\n", "\n  },\n")
	for key, text := range phrases {
		assertPair(t, "change", changeBlock, key, text)
	}
	for key, text := range jobResultText {
		assertPair(t, "change.jobResult", changeBlock, key, text)
	}
	for key, text := range commandStatusText {
		assertPair(t, "change.commandStatus", changeBlock, key, text)
	}
	for key, text := range commandActionText {
		assertPair(t, "change.commandAction", changeBlock, key, text)
	}
	for key, text := range durationText {
		assertPair(t, "", resources, key, text)
	}
	assertPair(t, "", resources, "none", noneText)

	planKinds := between(t, readLocale(t, filepath.Join(locales, "plan-change-kinds.ts")), "planChangeKindsZh", "};")
	for _, kind := range model.PlanChangeKinds {
		assertPair(t, "planChangeKindsZh", planKinds, kind, model.PlanChangeLabel(kind))
	}
}

func TestDescribe(t *testing.T) {
	cases := []struct {
		kind, detail string
		title        string
		sub          []string
	}{
		{KindRollout, `{}`, "发布", []string{"镜像没变，改的是 Pod 模板里的其它设置（如注解、探针、挂载）"}},
		{KindRollout, `{"resourcesChanged":true,"restarted":true,"envChanged":true,"images":[{"container":"web","from":"a","to":"b"}]}`,
			"发布", []string{"滚动重启", "web 的镜像从 a 换成 b", "改了资源申请或上限", "改了环境变量（个数没变）"}},
		{KindRollout, `{"envCount":{"from":3,"to":4}}`, "发布", []string{"环境变量从 3 个变成 4 个"}},
		{KindScale, `{"replicas":{"from":1,"to":2}}`, "副本数从 1 调到 2", nil},
		{KindScale, `{}`, "发布", nil},
		{KindScale, `{"replicas":{"from":2,"to":3},"scaledBy":"hpa","hpa":"checkout"}`, "HPA 自动把副本数从 2 调到 3", nil},
		{KindScale, `{"replicas":{"from":2,"to":1},"scaledBy":"manual","hpa":"checkout"}`, "手动把副本数从 2 调到 1", []string{"归 HPA checkout 管，会被改回"}},
		{KindScale, `{"replicas":{"from":2,"to":3},"scaledBy":"manual"}`, "手动把副本数从 2 调到 3", nil},
		{KindScale, `{"replicas":{"from":2,"to":3},"scaledBy":"unknown"}`, "副本数从 2 调到 3", nil},
		{KindJobFinished, `{"result":"succeeded","durationSeconds":45}`, "跑完了", []string{"成功 · 45 秒"}},
		{KindJobFinished, `{"result":"failed","durationSeconds":600}`, "跑完了", []string{"失败 · 10 分钟"}},
		{KindJobFinished, `{"result":"succeeded"}`, "跑完了", []string{"成功 · —"}},
		{KindCronJobStarted, `{"job":"backup-1"}`, "起了一个 Job：backup-1", nil},
		{KindCommand, `{"action":"set_resources","status":"success","commandId":"x"}`, "AtlHyper 下发的操作：改 CPU / 内存", []string{"成功"}},
		{KindPlanExecuted, `{"change":"set_resources","planId":"p"}`, "方案执行：改 CPU / 内存", nil},
		{KindPlanRolledBack, `{"change":"scale","planId":"p"}`, "方案没达标，已改回：调副本数", nil},
		{KindConfigChanged, `{"kind":"secret"}`, "内容改了", nil},
		{KindNodeCordoned, `{}`, "节点被封锁，不再接新的 Pod", nil},
		{KindNodeUncordoned, `{}`, "节点解除封锁", nil},
		{KindRollout, `not json`, "发布", []string{"镜像没变，改的是 Pod 模板里的其它设置（如注解、探针、挂载）"}},
	}
	for _, c := range cases {
		title, sub := Describe(c.kind, []byte(c.detail))
		if title != c.title || strings.Join(sub, "|") != strings.Join(c.sub, "|") {
			t.Errorf("%s %s → %q %q，期望 %q %q", c.kind, c.detail, title, sub, c.title, c.sub)
		}
	}
}

func readLocale(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s: %v", path, err)
	}
	return string(b)
}

func between(t *testing.T, text, start, end string) string {
	t.Helper()
	i := strings.Index(text, start)
	if i < 0 {
		t.Fatalf("找不到 %q", start)
	}
	rest := text[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		t.Fatalf("%q 之后找不到 %q", start, end)
	}
	return rest[:j]
}

func assertPair(t *testing.T, where, block, key, text string) {
	t.Helper()
	if !strings.Contains(block, key+`: "`+text+`"`) {
		t.Errorf("%s.%s：给模型的说法 %q 与变更列表不一致", where, key, text)
	}
}
