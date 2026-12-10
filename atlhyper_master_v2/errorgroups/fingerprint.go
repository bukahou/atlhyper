package errorgroups

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// Fingerprint 同一种错误的指纹：服务、错误类型、出错的操作三项，出错的是调用别人的那一段时再加上调的是谁。
// 先编成 JSON 数组再算摘要（⛔ 不用分隔符拼接：服务名或 span 名里出现分隔符时两种错误会撞成一个）。
// 没有对端时仍是三项（收请求一侧的种类，指纹与加对端之前相同）。
// 调用方的问题（类别非空）再加一项「class=<类别>」：带前缀，不会与对端那一项撞；服务端那一类的指纹与加类别之前相同
func Fingerprint(k apm.ErrorGroupKey) string {
	fields := []string{k.Service, k.ErrorType, k.Operation}
	if k.Peer != "" {
		fields = append(fields, k.Peer)
	}
	if k.Class != "" {
		fields = append(fields, "class="+k.Class)
	}
	b, _ := json.Marshal(fields) // 字符串编码不会失败
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:model.ErrorFingerprintLen]
}
