package ai

import (
	"strings"
	"testing"
	"unicode/utf8"

	"AtlHyper/atlhyper_master/store/database"
)

func TestConversationTitle(t *testing.T) {
	long := strings.Repeat("查一下结算服务", 20)
	cases := []struct{ name, question, want string }{
		{"放得下的原样留着", "checkout 为什么变慢", "checkout 为什么变慢"},
		{"换行和连着的空白收成一个空格", "  第一行\n\n第二行\t尾巴 ", "第一行 第二行 尾巴"},
		{"放不下时截断并写省略号", long, string([]rune(long)[:maxTitleRunes-1]) + "…"},
		{"截断处的空白不留在省略号前", strings.Repeat("a", maxTitleRunes-2) + " bbbb", strings.Repeat("a", maxTitleRunes-2) + "…"},
		{"没有内容", "  \n ", ""},
	}
	for _, c := range cases {
		got := conversationTitle(c.question)
		if got != c.want {
			t.Errorf("%s：得到 %q，期望 %q", c.name, got, c.want)
		}
		if n := utf8.RuneCountInString(got); n > maxTitleRunes {
			t.Errorf("%s：%d 个字，超过上限 %d", c.name, n, maxTitleRunes)
		}
	}
}

// 以前的标题由页面截到 40 个 UTF-16 单元就存下，没有省略号：正好这么长的按截断过的显示
func TestToConversation_OldCutTitle(t *testing.T) {
	cut := strings.Repeat("字", 40)
	emoji := strings.Repeat("字", 38) + "😀" // 表情占两个单元
	for in, want := range map[string]string{
		cut:                     cut + "…",
		emoji:                   emoji + "…",
		strings.Repeat("字", 39): strings.Repeat("字", 39),
		strings.Repeat("字", 41): strings.Repeat("字", 41),
		cut[:len(cut)-3] + "…":  cut[:len(cut)-3] + "…",
		"新对话":                   "新对话",
	} {
		if got := toConversation(&database.AIConversation{Title: in}).Title; got != want {
			t.Errorf("标题 %q 显示成 %q，期望 %q", in, got, want)
		}
	}
}
