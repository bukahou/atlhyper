package config

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// DomainList 一串域名（外部登录信任的域名），逗号分隔、不分大小写。
// 只收 ASCII 的写法（国际化域名填 xn-- 那种）：成员名单上的邮箱也只有这一种。写了却一项都读不出来、或有一项不像域名时报错：⛔ 不当成没填
type DomainList []string

// UnmarshalText 实现 encoding.TextUnmarshaler（env 解析时调用；变量为空时不调用）
func (l *DomainList) UnmarshalText(text []byte) error {
	const want = "域名（如 example.com，不带 @；国际化域名填 xn-- 开头的写法）"
	var domains []string
	for _, part := range strings.Split(string(text), ",") {
		domain := strings.TrimSpace(part)
		if domain == "" {
			continue
		}
		if !isDomain(domain) {
			return fmt.Errorf("%q 不是%s", domain, want)
		}
		domains = append(domains, strings.ToLower(domain))
	}
	if len(domains) == 0 {
		return fmt.Errorf("里面一项都没有；要填%s，不用这一项就把这个变量去掉", want)
	}
	*l = domains
	return nil
}

// isDomain 用点分开的至少两段，每段非空，没有空白、@、通配符与 ASCII 之外的字符
func isDomain(s string) bool {
	ascii := !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
	return ascii && strings.Contains(s, ".") && !strings.ContainsAny(s, "@* \t/:") && !slices.Contains(strings.Split(s, "."), "")
}
