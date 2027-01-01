package model

import "testing"

func TestAPIDestination(t *testing.T) {
	base := APIDestination("openai", "https://api.example.com/v1")
	for address, same := range map[string]bool{
		"https://api.example.com/v2":            true, // 只改路径
		"https://API.example.com:443/v1/":       true, // 同一处的别的写法
		"https://api.example.com./v1":           true,
		" https://api.example.com/v1?x=1 ":      true,
		"http://api.example.com/v1":             false, // 协议
		"https://api.example.com:8443/v1":       false, // 端口
		"https://api.example.net/v1":            false, // 主机
		"https://api.example.com@example.net/x": false, // 看着像、主机是后面那个
		"https://api.example.com.example.net/":  false,
		"":                                      false, // 换回默认地址
		"https://[::1":                          false,
	} {
		if got := base.SameAs(APIDestination("openai", address)); got != same {
			t.Errorf("%q：同一处 = %v", address, got)
		}
	}
	if base.SameAs(APIDestination("anthropic", "https://api.example.com/v1")) {
		t.Error("换了厂商应算换了去处")
	}
	if !APIDestination("openai", "").SameAs(APIDestination("openai", " ")) || APIDestination("openai", "").SameAs(APIDestination("gemini", "")) {
		t.Error("都没写地址：同一家是同一处，不同的两家不是")
	}
}
