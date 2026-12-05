package prompts

import (
	"fmt"
	"time"
)

// AskerTimeZone 附在这一次用户消息后面的一行：提问时的现在时刻（按提问人设备的时区写好）、时区名与 UTC 偏移
// （工具返回的时间是 UTC，按它换算；「最近 24 小时」从这个时刻往前算）。
// 放在消息里而不是系统提示词：系统提示词要逐字稳定，每次提问的时刻与设备的时区都不同
func AskerTimeZone(loc *time.Location, now time.Time) string {
	local := now.In(loc)
	_, offset := local.Zone()
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	return fmt.Sprintf("\n\n[提问时] 现在是 %s，时区 %s（UTC%s%02d:%02d）：回答里的时间按这个时区写，写作「%s」这样，不写成别的时区名。",
		local.Format("2006-01-02 15:04"), loc.String(), sign, offset/3600, offset%3600/60, local.Format("01-02 15:04"))
}

// aiLanguages AI 能用来写的语言：代码 → 给模型的写法（顺序即设置页上的顺序）。
// 对话跟提问人的界面语言、后台调查与复盘按设置，都只认这一张表
var aiLanguages = []struct{ code, name string }{{"zh", "中文"}, {"ja", "日本語"}}

// DefaultWritingLanguage 后台调查与复盘没设过写作语言时用的语言
const DefaultWritingLanguage = "zh"

// WritingLanguages AI 能用来写的语言代码（设置的可选项）
func WritingLanguages() []string {
	out := make([]string, 0, len(aiLanguages))
	for _, l := range aiLanguages {
		out = append(out, l.code)
	}
	return out
}

func languageName(code string) (string, bool) {
	for _, l := range aiLanguages {
		if l.code == code {
			return l.name, true
		}
	}
	return "", false
}

// WritingLanguageLine 附在后台调查、复盘起草、后台摘要的用户消息末尾的一行：报告用哪种语言写。
// 放在消息里：系统提示词逐字稳定，语言是设置、随时可能改。认不出的代码按默认语言写
func WritingLanguageLine(code string) string {
	name, ok := languageName(code)
	if !ok {
		name, _ = languageName(DefaultWritingLanguage)
	}
	return "\n\n[写作语言] 写给人看的文字（总结、根因、判断与依据、建议、复盘各段）用" + name + "写，技术术语、对象名与命令保留原文。"
}

// AskerLine 附在这一次用户消息后面的提问时信息：现在的时刻与时区（没有设备时区时按 UTC 写明），以及回答用的语言（跟提问人的界面语言）。
// 放在消息里：系统提示词逐字稳定，时刻、时区与界面语言每次提问都可能不同
func AskerLine(loc *time.Location, now time.Time, language string) string {
	if loc == nil {
		loc = time.UTC
	}
	line := AskerTimeZone(loc, now)
	if name, ok := languageName(language); ok {
		line += "回答用" + name + "写（提问人的界面语言）。"
	}
	return line
}
