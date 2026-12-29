package config

import (
	"fmt"
	"slices"
	"strings"
)

// EmailList、DomainList 一串邮箱、一串域名（外部登录的允许名单与信任的域名），逗号分隔、不分大小写。
// 写了却一项都读不出来、或有一项不像邮箱 / 域名时报错：⛔ 不当成没填（允许名单没填 = 谁都能来申请）
type (
	EmailList  []string
	DomainList []string
)

// UnmarshalText 实现 encoding.TextUnmarshaler（env 解析时调用；变量为空时不调用）
func (l *EmailList) UnmarshalText(text []byte) error {
	items, err := allowList(string(text), "邮箱（如 alice@example.com）", func(item string) bool {
		name, domain, ok := strings.Cut(item, "@")
		return ok && name != "" && isDomain(domain)
	})
	*l = items
	return err
}

// UnmarshalText 实现 encoding.TextUnmarshaler（env 解析时调用；变量为空时不调用）
func (l *DomainList) UnmarshalText(text []byte) error {
	items, err := allowList(string(text), "域名（如 example.com，不带 @）", isDomain)
	*l = items
	return err
}

func allowList(text, want string, valid func(string) bool) ([]string, error) {
	var items []string
	for _, part := range strings.Split(text, ",") {
		item := strings.ToLower(strings.TrimSpace(part))
		if item == "" {
			continue
		}
		if !valid(item) {
			return nil, fmt.Errorf("%q 不是%s", item, want)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("里面一项都没有；要填%s，不用这一项就把这个变量去掉", want)
	}
	return items, nil
}

// isDomain 用点分开的至少两段，每段非空，没有空白、@ 与通配符
func isDomain(s string) bool {
	return strings.Contains(s, ".") && !strings.ContainsAny(s, "@* \t/:") && !slices.Contains(strings.Split(s, "."), "")
}
