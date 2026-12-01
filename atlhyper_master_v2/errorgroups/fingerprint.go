package errorgroups

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"AtlHyper/model_v3/apm"
)

// fingerprintLen 指纹取 sha256 十六进制的前 16 位
const fingerprintLen = 16

// Fingerprint 同一种错误的指纹：服务、错误类型、出错的操作三项一起算。
// 三项先编成 JSON 数组再算摘要（⛔ 不用分隔符拼接：服务名或 span 名里出现分隔符时两种错误会撞成一个）
func Fingerprint(k apm.ErrorGroupKey) string {
	b, _ := json.Marshal([3]string{k.Service, k.ErrorType, k.Operation}) // 三个字符串编码不会失败
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:fingerprintLen]
}

// validFingerprint 地址里的指纹：16 位十六进制小写
func validFingerprint(fp string) bool {
	if len(fp) != fingerprintLen {
		return false
	}
	for _, c := range fp {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
