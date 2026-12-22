package ai

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// maxTitleRunes 对话标题最多几个字（含省略号）：侧栏放两行、面包屑再按宽度截
	maxTitleRunes = 80
	// oldTitleUnits 以前由页面截标题：固定留 40 个 UTF-16 单元，不带省略号
	oldTitleUnits = 40
	ellipsis      = "…"
)

// conversationTitle 由问题得出对话标题：空白收成一个空格，放不下时截断并以省略号结尾
func conversationTitle(question string) string {
	title := strings.Join(strings.Fields(question), " ")
	if utf8.RuneCountInString(title) <= maxTitleRunes {
		return title
	}
	return strings.TrimRight(string([]rune(title)[:maxTitleRunes-1]), " ") + ellipsis
}

// shownTitle 存着的标题怎么显示：正好是以前那个截断长度、又没有省略号的，按截断过的补上
func shownTitle(stored string) string {
	if len(utf16.Encode([]rune(stored))) == oldTitleUnits && !strings.HasSuffix(stored, ellipsis) {
		return stored + ellipsis
	}
	return stored
}
