package membership_test

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// 填的是不是一个邮箱、名单上写成什么
func TestParseEmail(t *testing.T) {
	for raw, want := range map[string]string{
		" Alice@Example.COM ": "alice@example.com", "a.b+c@sub.example.co.jp": "a.b+c@sub.example.co.jp", "x@xn--r8jz45g.jp": "x@xn--r8jz45g.jp",
		"": "", "alice": "", "alice@localhost": "", "Alice <alice@example.com>": "", "a@b@example.com": "", "alice@例え.jp": "", "alice@foo_bar.com": "",
		"alice@-example.com": "", "alice@example-.com": "", "alice@example..com": "", "alice@example.com.": "", "alice@exam ple.com": "",
		strings.Repeat("a", 250) + "@example.com":   "",
		"al\u200bi\u200dce\u2060@exam\u00adple.com": "alice@example.com", "\ufeffalice@example.com\u200e": "alice@example.com", "a\u034fl\u3164ice\ufe0f@example.com": "alice@example.com", // 看不见的字符去掉再判
		"\u200b": "", "alice@example.com\nbob@example.com": "", "alice \u200b@example.com": "", // 换行、中间的空格不是看不见的
		"\u212Aate@example.com": "\u212aate@example.com", "a@ban\u212A.example": "", // 只有 A–Z 变小写
	} {
		if got, ok := membership.ParseEmail(raw); ok != (want != "") || ok && got != want {
			t.Errorf("%q → %q %v", raw, got, ok)
		}
	}
}
