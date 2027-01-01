// atlhyper_master_v2/model/code_fix.go
// 代码修改建议对着原文写成「− / +」（GET /api/v2/aiops/incidents/{id}/code-fixes）
package model

// CodeFixList 一起事件最近那份调查结论里的代码修改建议
type CodeFixList struct {
	Items []CodeFixView `json:"items"`
}

// CodeFixView 一条建议，连同对着它按的那个提交的原文写出的改动
type CodeFixView struct {
	InvestigationCodeFix
	// Lines 原文与建议按行排在一起（前后各带几行原文）；对不上原文时为空数组，页面退回只显示建议的写法
	Lines []CodeFixLine `json:"lines"`
	// NoDiff 为什么没有 Lines；有的时候为空串
	NoDiff string `json:"noDiff"`
}

// 为什么写不成「− / +」（CodeFixView.NoDiff）
const (
	CodeFixNoSuggestion = "no_suggestion" // 建议只有文字，没有写法
	CodeFixNotAligned   = "not_aligned"   // 建议的写法与那几行原文对不上（不像同一段、几乎整段都删掉，或与原文一样）
	CodeFixUnreadable   = "unreadable"    // 原文读不到（没连 GitHub、限流、仓库或文件不在，或是凭据类文件）
)

// 一行是哪一种（CodeFixLine.Op）
const (
	CodeFixSame = "same" // 原文没动的
	CodeFixDel  = "del"  // 去掉的
	CodeFixAdd  = "add"  // 加上的
)

// CodeFixLine 一行
type CodeFixLine struct {
	Op string `json:"op"`
	// Line same、del：原文的行号；add：改完之后的行号
	Line int    `json:"line"`
	Text string `json:"text"`
}
