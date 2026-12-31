package history

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// 说明书三种语言写的留多久与程序清理用的是同一个数
func TestREADME_HowLongItIsKept(t *testing.T) {
	days := func(d time.Duration) int { return int(d / (24 * time.Hour)) }
	if days(KeepDays) != 365 {
		t.Fatalf("按天的留 %d 天：说明书写的是 1 年，要一起改", days(KeepDays))
	}
	for path, row := range map[string]string{
		"README.md":                       "| %d days per hour, 1 year per day |",
		"docs/static/readme/README_zh.md": "| 按小时 %d 天，按天 1 年 |",
		"docs/static/readme/README_ja.md": "| 1 時間ごとに %d 日、1 日ごとに 1 年 |",
	} {
		content, err := os.ReadFile("../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf(row, days(KeepHours)); !strings.Contains(string(content), want) {
			t.Errorf("%s 里没有「%s」", path, want)
		}
	}
}
