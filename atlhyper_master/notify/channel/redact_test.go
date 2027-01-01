package channel_test

import (
	"testing"

	"AtlHyper/atlhyper_master/notify/channel"
)

func TestScrubSecrets(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		secrets []string
		want    string
	}{
		{"替换出现的凭据", "auth failed for pw-123 again pw-123", []string{"pw-123"}, "auth failed for [已隐藏] again [已隐藏]"},
		{"空凭据不参与替换", "plain text", []string{""}, "plain text"},
		{"过短的凭据不替换（否则会把正常文字打碎）", "a b c", []string{"a"}, "a b c"},
		{"长的先替换：不留下短凭据打碎后的残片", "x secret-long-value y", []string{"secret", "secret-long-value"}, "x [已隐藏] y"},
	}
	for _, c := range cases {
		if got := channel.ScrubSecrets(c.text, c.secrets...); got != c.want {
			t.Errorf("%s：得到 %q，期望 %q", c.name, got, c.want)
		}
	}
}
