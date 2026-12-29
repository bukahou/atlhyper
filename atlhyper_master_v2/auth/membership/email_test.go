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
		strings.Repeat("a", 250) + "@example.com": "",
	} {
		if got, ok := membership.ParseEmail(raw); ok != (want != "") || ok && got != want {
			t.Errorf("%q → %q %v", raw, got, ok)
		}
	}
}
