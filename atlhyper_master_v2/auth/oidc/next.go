package oidc

import (
	"net/url"
	"strings"
)

// isSafeNext 登录后回跳的地址只认本站路径。
// 浏览器解析网址前会删掉制表符与换行（"/\t/evil" 变成协议相对的 "//evil"），
// 反斜杠在部分浏览器上等同斜杠，所以先拒绝控制字符与反斜杠，再解析成结构判断没有协议与主机。
func isSafeNext(next string) bool {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return false
	}
	for _, r := range next {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return false
		}
	}
	u, err := url.Parse(next)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//")
}
