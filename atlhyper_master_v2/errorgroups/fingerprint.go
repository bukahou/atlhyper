package errorgroups

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// Fingerprint 同一种错误的指纹：服务、错误类型、出错的操作三项一起算。
// 三项先编成 JSON 数组再算摘要（⛔ 不用分隔符拼接：服务名或 span 名里出现分隔符时两种错误会撞成一个）
func Fingerprint(k apm.ErrorGroupKey) string {
	b, _ := json.Marshal([3]string{k.Service, k.ErrorType, k.Operation}) // 三个字符串编码不会失败
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:model.ErrorFingerprintLen]
}
