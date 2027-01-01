package errorgroups

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// Fingerprint 同一种错误的指纹：服务、错误类型、出错的操作三项，出错的是调用别人的那一段时再加上调的是谁，
// 调用方的问题再加「class=<类别>」，最后是服务的命名空间「ns=<命名空间>」与环境「env=<环境>」（没报环境时不加这一项）。
// 先编成 JSON 数组再算摘要（⛔ 不用分隔符拼接：服务名或 span 名里出现分隔符时两种错误会撞成一个）。
// 加前缀的几项不会与对端那一项撞；命名空间那一项总在，所以与 LegacyFingerprint 不会相同
func Fingerprint(k apm.ErrorGroupKey) string {
	fields := legacyFields(k)
	fields = append(fields, "ns="+k.Namespace)
	if k.Environment != "" {
		fields = append(fields, "env="+k.Environment)
	}
	return digest(fields)
}

// LegacyFingerprint 第 3 版分法（apm.ErrorGroupLegacyScheme，不含命名空间与环境）的指纹：同一种错误在几个命名空间 / 环境里
// 分成的几种，旧指纹相同。用来接上分法改之前记下的（第一次出现、已知、盯着它的告警条件）
func LegacyFingerprint(k apm.ErrorGroupKey) string {
	return digest(legacyFields(k))
}

// legacyFields 第 3 版的几项：没有对端时仍是三项（收请求一侧的种类）；服务端那一类不加类别
func legacyFields(k apm.ErrorGroupKey) []string {
	fields := []string{k.Service, k.ErrorType, k.Operation}
	if k.Peer != "" {
		fields = append(fields, k.Peer)
	}
	if k.Class != "" {
		fields = append(fields, "class="+k.Class)
	}
	return fields
}

func digest(fields []string) string {
	b, _ := json.Marshal(fields) // 字符串编码不会失败
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:model.ErrorFingerprintLen]
}
