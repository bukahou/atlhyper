package toolkit

import "encoding/json"

// 交给模型的与库里存的不同的结果：结果里有一部分只交给同步等待方（如工作负载现状里的容器日志），其余照存。
// 带它的结果是 {"forModel": "...", "stored": "..."}：模型、MCP 客户端与流给页面的这一次拿 forModel，对话消息与调查步骤只存 stored
type partlyStored struct {
	ForModel string `json:"forModel"`
	Stored   string `json:"stored"`
}

// WithStored 把给模型的全文与库里存的那一份包成工具结果
func WithStored(forModel, stored string) (string, error) {
	b, err := json.Marshal(partlyStored{ForModel: forModel, Stored: stored})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SplitStored 拆成给模型的全文与库里存的那一份；不是这种结果时 ok 为 false
func SplitStored(result string) (forModel, stored string, ok bool) {
	var r partlyStored
	if json.Unmarshal([]byte(result), &r) != nil || r.Stored == "" || r.ForModel == "" {
		return "", "", false
	}
	return r.ForModel, r.Stored, true
}
