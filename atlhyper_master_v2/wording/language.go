// Package wording 后台写给人看的字：能用哪几种语言，每种语言的那份文案，与文案模板的填法。
//
// 通知（Slack、邮件）的句子全部从这里取；事件与方案里反复出现的叫法（信号、原因、对象类型、改动类型）也在这里，
// 给模型看的中文用的是同一份。页面的文案在前端的语言文件里，两边都有的词由测试逐条核对。
// 本包不依赖别的业务包：键是各处的代码值。
package wording

// Language 后台写作的语言代码
type Language string

const (
	Chinese  Language = "zh"
	Japanese Language = "ja"
	English  Language = "en"
)

// Default 没设过后台写作语言时用的语言；给模型看的上下文与工具结果也一直用它
const Default = Chinese

// languages 能用的语言（顺序即设置页上的顺序），与给模型看的写法（「用 X 写」）
var languages = []struct {
	code Language
	name string
}{{Chinese, "中文"}, {Japanese, "日本語"}, {English, "English"}}

// Languages 能用的语言代码
func Languages() []Language {
	out := make([]Language, 0, len(languages))
	for _, l := range languages {
		out = append(out, l.code)
	}
	return out
}

// Parse 认一个语言代码；认不出时 ok 为假
func Parse(code string) (lang Language, ok bool) {
	for _, l := range languages {
		if string(l.code) == code {
			return l.code, true
		}
	}
	return "", false
}

// Name 这种语言自己的叫法
func (l Language) Name() string {
	for _, x := range languages {
		if x.code == l {
			return x.name
		}
	}
	return string(l)
}

// Of 一种语言的文案；认不出的按默认语言
func Of(lang Language) *Copy {
	switch lang {
	case Japanese:
		return &japanese
	case English:
		return &english
	}
	return &chinese
}
