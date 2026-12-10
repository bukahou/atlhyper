package toolkit

import (
	"encoding/json"
	"fmt"
)

// figureKey 工具结果里「给人看的图」的键。带图的结果是 {"forModel": "...", "figure": {...}}：
// 对话把图推给前端并随消息存下，交给模型的只有 forModel 那一句（不把整张图的数据塞进上下文）
const figureKey = "figure"

type shown struct {
	ForModel string          `json:"forModel"`
	Figure   json.RawMessage `json:"figure"`
}

// WithFigure 把一张图与给模型的一句话包成工具结果
func WithFigure(forModel string, figure any) (string, error) {
	raw, err := json.Marshal(figure)
	if err != nil {
		return "", fmt.Errorf("序列化图: %w", err)
	}
	b, err := json.Marshal(shown{ForModel: forModel, Figure: raw})
	if err != nil {
		return "", fmt.Errorf("序列化带图的结果: %w", err)
	}
	return string(b), nil
}

// SplitFigure 带图的工具结果拆成给模型的话与图；不是带图的结果时 ok 为 false
func SplitFigure(result string) (forModel string, figure json.RawMessage, ok bool) {
	var s shown
	if json.Unmarshal([]byte(result), &s) != nil || len(s.Figure) == 0 || s.Figure[0] != '{' {
		return "", nil, false
	}
	return s.ForModel, s.Figure, true
}
