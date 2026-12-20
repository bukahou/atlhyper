package toolkit

import "encoding/json"

// 工具结果里「只记下读了什么」的那一句：带它的结果是 {"forModel": "...", "record": "..."}。
// 模型拿到 forModel 全文；调查步骤只存 record（如读代码：仓库、提交、路径、行段，⛔ 不存代码原文）
type recorded struct {
	ForModel string `json:"forModel"`
	Record   string `json:"record"`
}

// WithRecord 把给模型的全文与存进步骤的那一句包成工具结果
func WithRecord(forModel, record string) (string, error) {
	b, err := json.Marshal(recorded{ForModel: forModel, Record: record})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SplitRecord 带「只记下读了什么」的结果拆成给模型的全文与那一句；不是这种结果时 ok 为 false
func SplitRecord(result string) (forModel, record string, ok bool) {
	var r recorded
	if json.Unmarshal([]byte(result), &r) != nil || r.Record == "" || r.ForModel == "" {
		return "", "", false
	}
	return r.ForModel, r.Record, true
}
