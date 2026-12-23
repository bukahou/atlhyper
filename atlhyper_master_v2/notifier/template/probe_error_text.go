package template

import "AtlHyper/model_v3/probe"

// probeErrorText 外部探测最近一次失败：失败类别的中文说法，或状态码（收到了回应但不算打得开）
func probeErrorText(code string) string {
	switch code {
	case "":
		return ""
	case probe.ErrorDNS:
		return "域名解析失败"
	case probe.ErrorConnect:
		return "连不上"
	case probe.ErrorTLS:
		return "加密握手失败（证书有问题）"
	case probe.ErrorCertUntrusted:
		return "证书不受信任（自签或私有 CA；用浏览器打开会先看到警告）"
	case probe.ErrorCertExpired:
		return "证书过期，或还没生效"
	case probe.ErrorCertName:
		return "证书与域名对不上"
	case probe.ErrorTimeout:
		return "超时"
	case probe.ErrorOther:
		return "其它错误"
	}
	return "状态码 " + code
}
