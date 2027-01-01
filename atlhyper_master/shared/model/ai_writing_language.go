package model

import "errors"

// AIWritingLanguage 设置 · AI 的「AI 用什么语言写」：后台调查、复盘起草、后台摘要按它写（对话跟提问人的界面语言）
type AIWritingLanguage struct {
	Language string   `json:"language"` // 现在的语言代码
	Default  string   `json:"default"`  // 没设过时用的语言
	Options  []string `json:"options"`  // 可选的语言代码（后端给，页面按代码出名字）
}

// AIWritingLanguageUpdate 改写作语言
type AIWritingLanguageUpdate struct {
	Language string `json:"language"`
}

// ErrWritingLanguageInvalid 不在可选项里
var ErrWritingLanguageInvalid = errors.New("写作语言不在可选项里")
