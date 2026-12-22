// atlhyper_master_v2/model/insight.go
// 每页顶上那句结论（GET /api/v2/insights/{scope}）：后端只给代码和参数，句子模板在前端（中日两套）
package model

// Insight 一页的结论
type Insight struct {
	Scope    string          `json:"scope"`
	Tone     Tone            `json:"tone"`     // ok / warn / crit
	Headline Phrase          `json:"headline"` // 粗体那句
	Detail   []Phrase        `json:"detail"`   // 跟在后面的补充句，按顺序
	Actions  []InsightAction `json:"actions"`  // 右侧按钮，按顺序
}

// Phrase 一句话：代码 + 参数（参数是字符串或数字，单位由代码的模板定）
type Phrase struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params"`
}

// InsightAction 右侧的一个按钮：去哪儿由前端按 code 与 target 决定
type InsightAction struct {
	Code   string        `json:"code"`
	Target InsightTarget `json:"target"`
}

// InsightTarget 按钮指向的对象
type InsightTarget struct {
	Kind string `json:"kind"` // node / capacity / incident / …
	Ref  string `json:"ref"`  // 对象的名称或编号；不需要时为空串
	// Name 按钮上写的对象名（ref 是编号、不便给人看时给，如事件按主体名）；不需要时省略
	Name string `json:"name,omitempty"`
}

// NewPhrase 便捷构造
func NewPhrase(code string, params map[string]any) Phrase {
	if params == nil {
		params = map[string]any{}
	}
	return Phrase{Code: code, Params: params}
}
