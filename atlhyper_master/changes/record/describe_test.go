package record

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 变更列表（前端 ui-resources-zh.ts 的 change 一节、plan-change-kinds.ts）与给模型的说法一字不差：
// 两边任何一边改了说法而另一边没改，这里失败
func TestPhrases_SameAsChangeList(t *testing.T) {
	locales := filepath.Join("..", "..", "..", "atlhyper_web", "src", "i18n", "locales")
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
	for _, m := range []struct {
		where string
		texts map[string]string
	}{{"change.part", partText}, {"change.origin", originText}, {"change.setting", settingText}, {"change.settingOp", settingOpText}} {
		for key, text := range m.texts {
			assertPair(t, m.where, changeBlock, key, text)
		}
	}
	duration := between(t, readLocale(t, filepath.Join(locales, "ui-incidents-zh.ts")), "\n  duration: {", "},\n")
	for unit, text := range durationText {
		assertPair(t, "duration", duration, unit, text)
	}
	// 用时的规则（到几秒进位、到多久换单位、零头写不写）：同一张表两边各核一遍，
	// 页面那一边在 atlhyper_web/src/ui/resources/change-text.test.ts
	var spans []struct {
		Seconds int64  `json:"seconds"`
		Text    string `json:"text"`
	}
	if err := json.Unmarshal([]byte(readLocale(t, filepath.Join("testdata", "durations.json"))), &spans); err != nil || len(spans) == 0 {
		t.Fatalf("读用时的对照表: %v（%d 条）", err, len(spans))
	}
	for _, s := range spans {
		if got := durationWords(&s.Seconds); got != s.Text {
			t.Errorf("用时 %d 秒写成 %q，页面写 %q", s.Seconds, got, s.Text)
		}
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
		{KindRollout, `{"resourcesChanged":true,"sidecars":["store","proxy","store"]}`, "发布", []string{"改了资源申请或上限", "改到了 sidecar：proxy、store"}},
		{KindRollout, `{"envCount":{"from":3,"to":4}}`, "发布", []string{"环境变量从 3 个变成 4 个"}},
		{KindScale, `{"replicas":{"from":1,"to":2}}`, "副本数从 1 调到 2", nil},
		{KindScale, `{}`, "发布", nil},
		{KindScale, `{"replicas":{"from":2,"to":3},"scaledBy":"hpa","hpa":"checkout"}`, "HPA 自动把副本数从 2 调到 3", nil},
		{KindScale, `{"replicas":{"from":2,"to":1},"scaledBy":"manual","hpa":"checkout"}`, "副本数从 2 调到 1", []string{"归 HPA checkout 管，会被改回"}},
		{KindScale, `{"replicas":{"from":2,"to":3},"scaledBy":"manual"}`, "副本数从 2 调到 3", nil},
		{KindScale, `{"replicas":{"from":2,"to":3},"scaledBy":"unknown"}`, "副本数从 2 调到 3", nil},
		{KindJobFinished, `{"result":"succeeded","durationSeconds":45}`, "跑完了", []string{"成功 · 45 秒"}},
		{KindJobFinished, `{"result":"failed","durationSeconds":600}`, "跑完了", []string{"失败 · 10 分钟"}},
		{KindJobFinished, `{"result":"succeeded"}`, "跑完了", []string{"成功 · —"}},
		{KindCronJobStarted, `{"job":"backup-1"}`, "起了一个 Job：backup-1", nil},
		{KindNodeRebooted, `{"kernel":{"from":"7.0.0-43-generic","to":"7.0.0-44-generic"}}`, "节点重启", []string{"内核 7.0.0-43-generic → 7.0.0-44-generic"}},
		{KindNodeRebooted, `{"kernelVersion":"6.8.0-1"}`, "节点重启", []string{"内核没变（6.8.0-1）"}},
		{KindNodeRebooted, `{}`, "节点重启", nil},
		{KindPodImageChanged, `{"container":"app","from":"a:1","to":"pause:3","template":"a:1","restored":false}`, "Pod 的镜像被就地改动", []string{"app 的镜像从 a:1 换成 pause:3", "模板写的是 a:1"}},
		{KindPodImageChanged, `{"container":"app","from":"pause:3","to":"a:1","template":"a:1","restored":true}`, "Pod 的镜像被就地换回了模板写的", []string{"app 的镜像从 pause:3 换成 a:1"}},
		{KindPodImageChanged, `{"container":"app","from":"","to":"pause:3","template":"a:1","restored":false}`, "Pod 的镜像与模板不一致", []string{"app 现在是 pause:3", "模板写的是 a:1"}},
		{KindCommand, `{"action":"set_resources","status":"success","commandId":"x"}`, "AtlHyper 下发的操作：改 CPU / 内存", []string{"成功"}},
		{KindPlanExecuted, `{"change":"set_resources","planId":"p"}`, "方案执行：改 CPU / 内存", nil},
		{KindPlanRolledBack, `{"change":"scale","planId":"p"}`, "方案没达标，已改回：调副本数", nil},
		{KindConfigChanged, `{"kind":"secret"}`, "内容改了", nil},
		{KindNodeCordoned, `{}`, "节点被封锁，不再接新的 Pod", nil},
		{KindNodeUncordoned, `{}`, "节点解除封锁", nil},
		{KindRollout, `not json`, "发布", []string{"镜像没变，改的是 Pod 模板里的其它设置（如注解、探针、挂载）"}},
	}
	for _, c := range cases {
		title, sub := Describe(model.ChangeItem{Kind: c.kind, Detail: []byte(c.detail)})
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

// 来源那一行、发布改了哪一类、设置的修改：与变更列表的拼法相同
func TestDescribe_OriginPartsSettings(t *testing.T) {
	cases := []struct {
		item  model.ChangeItem
		title string
		sub   []string
	}{
		{model.ChangeItem{Kind: KindRollout, Origin: OriginArgoCD, Detail: []byte(`{"resourcesChanged":true,"argoApp":"shop","argoRevision":"abc1234","argoAutomated":false}`), Actor: "someone"},
			"发布", []string{"改了资源申请或上限", "来源：Argo CD 手动同步 shop（提交 abc1234）（someone 操作）"}},
		{model.ChangeItem{Kind: KindRollout, Origin: OriginArgoCD, Detail: []byte(`{"argoApp":"shop","argoAutomated":true,"parts":["probes","volumes"]}`)},
			"发布", []string{"改了健康检查（探针）", "改了卷或挂载", "来源：Argo CD 自动同步 shop"}},
		{model.ChangeItem{Kind: KindScale, Origin: OriginAtlHyper, Detail: []byte(`{"replicas":{"from":1,"to":2},"scaledBy":"manual","commandId":"c"}`), Actor: "ops"},
			"副本数从 1 调到 2", []string{"来源：AtlHyper 下发（ops 操作）"}},
		{model.ChangeItem{Kind: KindRollout, Origin: OriginRestart, Detail: []byte(`{"restarted":true,"client":"kubectl-rollout"}`)},
			"发布", []string{"滚动重启", "来源：滚动重启（kubectl-rollout）"}},
		{model.ChangeItem{Kind: KindRollout, Origin: OriginUnknown, Detail: []byte(`{"clients":["helm","x"]}`)},
			"发布", []string{"镜像没变，改的是 Pod 模板里的其它设置（如注解、探针、挂载）", "来源：认不出是谁改的（改过它的客户端：helm、x）"}},
		{model.ChangeItem{Kind: KindSettingChanged, Origin: OriginAtlHyper, Detail: []byte(`{"setting":"probe","op":"update","host":"a.example.com"}`)},
			"修改了外部探测的配置", nil},
		{model.ChangeItem{Kind: KindSettingChanged, Origin: OriginAtlHyper, Detail: []byte(`{"setting":"alert_condition","op":"disable","conditionName":"慢","fields":[{"key":"enabled","from":"true","to":"false"},{"key":"x","from":null,"to":"1"}]}`)},
			"停用了告警条件", []string{"条件：慢", "enabled：true → false", "x：1（更早的值没有记录）"}},
		{model.ChangeItem{Kind: KindCommand, Origin: OriginAtlHyper, Detail: []byte(`{"action":"scale","status":"success"}`)},
			"AtlHyper 下发的操作：调副本数", []string{"成功"}},
		{model.ChangeItem{Kind: KindJobFinished, Origin: OriginNone, Detail: []byte(`{"result":"succeeded"}`)},
			"跑完了", []string{"成功 · —"}},
		{model.ChangeItem{Kind: KindJobFinished, Origin: OriginManual, Detail: []byte(`{"result":"succeeded","client":"kubectl-create"}`)},
			"跑完了", []string{"成功 · —", "来源：手动（kubectl-create）"}},
	}
	for _, c := range cases {
		title, sub := Describe(c.item)
		if title != c.title || strings.Join(sub, "|") != strings.Join(c.sub, "|") {
			t.Errorf("%s %s → %q %q，期望 %q %q", c.item.Kind, c.item.Detail, title, sub, c.title, c.sub)
		}
	}
}
