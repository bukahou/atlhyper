// 核对文字里的时间都带时区偏移
package investigation

import (
	"regexp"
	"strings"
	"testing"
)

var (
	fullStamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
	bareClock = regexp.MustCompile(`\d{1,2}:\d{2}`)
)

// assertOneOffset 文字里的时间都是带偏移的完整时刻、偏移都是 want；去掉它们（与时区说明）之后不剩不带时区的钟点
func assertOneOffset(t *testing.T, name, text, want string) {
	t.Helper()
	stamps := fullStamp.FindAllString(text, -1)
	if len(stamps) == 0 {
		t.Errorf("%s：一个时间都没有？\n%s", name, text)
	}
	for _, s := range stamps {
		if !strings.HasSuffix(s, want) {
			t.Errorf("%s：%s 不是 %s", name, s, want)
		}
	}
	rest := strings.ReplaceAll(fullStamp.ReplaceAllString(text, ""), "UTC"+want, "")
	if left := bareClock.FindAllString(rest, -1); len(left) > 0 {
		t.Errorf("%s：还有不带时区的时间 %v：\n%s", name, left, text)
	}
}
