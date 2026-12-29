package membership

import (
	"net/mail"
	"strings"

	"AtlHyper/atlhyper_master_v2/database"
)

// maxEmailBytes 邮箱最长多少字节（RFC 5321 的路径上限）
const maxEmailBytes = 254

// ParseEmail 填的是不是一个邮箱：是的话给出名单上的写法（见 database.NormalizeEmail）。加进名单、改邮箱、要验证码、给自己补一个，
// 都用这一条判。带着名字的、域名里没有点的不算；域名只收 ASCII 的写法（国际化域名填 xn-- 那种），
// 不然存下来的与内核拿来找人的（总是 ASCII）对不上，他永远登不进来
func ParseEmail(raw string) (email string, ok bool) {
	email = database.NormalizeEmail(raw)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > maxEmailBytes {
		return email, false
	}
	return email, isHostname(email[strings.LastIndexByte(email, '@')+1:])
}

// isHostname 用点分开的至少两段，每段是小写字母、数字与连字符，连字符不在两头
func isHostname(domain string) bool {
	labels := strings.Split(domain, ".")
	for _, label := range labels {
		if label == "" || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
	}
	return len(labels) > 1
}
