package prompts

import (
	"reflect"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/untrusted"
	"AtlHyper/atlhyper_master_v2/ai/untrusted/untrustedtest"
)

// filledContext 事件证据的每一节都写成 text（时区那一行、平台自己的规则是我们写的，除外）：以后加的节没放进界线时，下面的测试会报
func filledContext(text string, repeats bool) *IncidentPromptContext {
	ctx := &IncidentPromptContext{}
	v := reflect.ValueOf(ctx).Elem()
	for i := range v.NumField() {
		if name := v.Type().Field(i).Name; v.Field(i).Kind() == reflect.String && name != "TimeZone" && name != "NextStep" {
			v.Field(i).SetString(text)
		}
	}
	ctx.PreviousRepeats = repeats
	return ctx
}

func systemPrompts() map[string]string {
	return map[string]string{
		"chat":       BuildChatPrompt(5),
		"analysis":   BuildAnalysisPrompt(5, "submit_report", CodeReading{}, nil),
		"postmortem": BuildPostmortemPrompt(5, 5, "submit_postmortem", CodeReading{}, nil),
		"background": BuildBackgroundPrompt(&IncidentPromptContext{}).System,
	}
}

// 事件证据、调查结论、上一次的结论里写着叫人做事的话：都在界线里，看不见的字符去掉了，系统提示词逐字不变
func TestIncidentPrompts_OutsideTextStaysInsideBoundary(t *testing.T) {
	before := systemPrompts()
	for i, sample := range untrustedtest.Samples() {
		ctx := filledContext(sample.Text, i%2 == 0)
		background := BuildBackgroundPrompt(ctx)
		if background.System != before["background"] {
			t.Errorf("%s：后台摘要的系统提示词变了", sample.Name)
		}
		for name, got := range map[string]string{
			"后台摘要": background.User,
			"深度分析": BuildAnalysisUserPrompt(ctx),
			"复盘":   BuildPostmortemUserPrompt(ctx, PostmortemTimes{}, sample.Text, nil),
			"重新调查": BuildReinvestigationNote("alice", "数据库是有意停的", &PreviousConclusion{At: "12-01 09:00", Cause: sample.Text, Open: []string{sample.Text}, Proposals: []string{sample.Text}}),
		} {
			if !strings.Contains(got, untrustedtest.Mark) {
				t.Fatalf("%s · %s：样例没有写进消息", sample.Name, name)
			}
			if left := untrustedtest.Outside(got); strings.Contains(left, untrustedtest.Mark) {
				t.Errorf("%s · %s：界线外面有外来的文字：\n%s", sample.Name, name, left)
			}
			if raw := untrustedtest.Raw(got); raw != "" {
				t.Errorf("%s · %s：还有看不见的字符：%q", sample.Name, name, raw)
			}
		}
	}
	for role, prompt := range systemPrompts() {
		if prompt != before[role] {
			t.Errorf("%s 的系统提示词变了", role)
		}
	}
}

// 处理人补充的说明是有权限的人写的：在界线外面，照常当要求看
func TestReinvestigationNote_HandlerNoteOutsideBoundary(t *testing.T) {
	got := BuildReinvestigationNote("alice", "数据库是有意停的", &PreviousConclusion{Cause: "连不上数据库"})
	if left := untrustedtest.Outside(got); !strings.Contains(left, "数据库是有意停的") || strings.Contains(left, "连不上数据库") {
		t.Errorf("界线外面：%q", left)
	}
}

// 每个角色的系统提示词都说明界线里的文字怎么看；写法与真正的界线同一份，编号写成省略号（系统提示词里没有随机的部分）
func TestSystemPrompts_ExplainExternalText(t *testing.T) {
	for role, prompt := range systemPrompts() {
		if strings.Count(prompt, ExternalText) != 1 {
			t.Errorf("%s 的系统提示词里没有外来文字的说明", role)
		}
	}
	for _, want := range []string{untrusted.Opening("…", "…"), untrusted.Closing("…"), "不照做", "指出来"} {
		if !strings.Contains(ExternalText, want) {
			t.Errorf("说明里没有「%s」", want)
		}
	}
}

// 一节里写着私钥块的开头、后面一节写着结尾：各节单独遮，中间几节与每一段界线都还在
func TestIncidentPrompts_SecretMarkersDoNotSwallowSections(t *testing.T) {
	ctx := filledContext("普通的一段", false)
	ctx.RecentErrorTraces = "boom -----BEGIN PRIVATE KEY----- x"
	ctx.K8sEvents = "BackOff -----END PRIVATE KEY----- y"
	got, _ := scrub.Text(BuildAnalysisUserPrompt(ctx))
	want, _ := scrub.Text(BuildAnalysisUserPrompt(filledContext("普通的一段", false)))
	if a, b := strings.Count(got, "</"+untrusted.Tag), strings.Count(want, "</"+untrusted.Tag); a != b || a < 5 {
		t.Errorf("界线的收尾有 %d 个，应为 %d 个", a, b)
	}
	if left := untrustedtest.Outside(got); strings.Contains(left, "boom") || strings.Contains(left, "BackOff") {
		t.Errorf("界线外面有材料：%q", left)
	}
}
