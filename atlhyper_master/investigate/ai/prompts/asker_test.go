package prompts

import (
	"AtlHyper/atlhyper_master/shared/wording"
	"slices"
	"strings"
	"testing"
	"time"
)

// 第 3 题里把「现在」写成了别的时刻、时区写成了别的名字：提问时的现在时刻与时区由系统给出（按提问人的时区写好），模型不用猜
func TestAskerLineHasCurrentTime(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	now := time.Date(2026, 12, 5, 13, 36, 0, 0, time.UTC)
	line := AskerTimeZone(tokyo, now)
	for _, want := range []string{"2026-12-05T22:36:00+09:00", "Asia/Tokyo", "UTC+09:00"} {
		if !strings.Contains(line, want) {
			t.Errorf("提问人那一行要有 %q：%q", want, line)
		}
	}
}

// 回答跟提问人的界面语言；没有设备时区时按 UTC 写明现在的时刻
func TestAskerLineLanguage(t *testing.T) {
	now := time.Date(2026, 12, 5, 13, 36, 0, 0, time.UTC)
	if line := AskerLine(nil, now, "ja"); !strings.Contains(line, "日本語") || !strings.Contains(line, "2026-12-05T13:36:00+00:00") || !strings.Contains(line, "UTC") {
		t.Errorf("日文界面：%q", line)
	}
	if line := AskerLine(nil, now, "en"); !strings.Contains(line, "没有明说用哪种语言回答时，用English写") {
		t.Errorf("英文界面：%q", line)
	}
	if line := AskerLine(nil, now, "fr"); strings.Contains(line, "语言回答") {
		t.Errorf("认不出的语言不写：%q", line)
	}
}

// 后台写作语言：一张表管可选项与给模型的写法；认不出的按默认语言；对话的语言行用同一张表
func TestWritingLanguageLine(t *testing.T) {
	if got := wording.Languages(); !slices.Equal(got, []wording.Language{"zh", "ja", "en"}) {
		t.Fatalf("可选项：%v", got)
	}
	if line := WritingLanguageLine("ja"); !strings.Contains(line, "用日本語写") || !strings.HasPrefix(line, "\n\n[写作语言]") {
		t.Errorf("日文：%q", line)
	}
	if line := WritingLanguageLine("en"); !strings.Contains(line, "用English写") {
		t.Errorf("英文：%q", line)
	}
	for _, lang := range wording.Languages() {
		if name, ok := languageName(string(lang)); !ok || !strings.Contains(WritingLanguageLine(string(lang)), "用"+name+"写") {
			t.Errorf("%s 没有给模型的写法", lang)
		}
	}
	if WritingLanguageLine("fr") != WritingLanguageLine(DefaultWritingLanguage) || !strings.Contains(WritingLanguageLine("zh"), "用中文写") {
		t.Error("认不出的按默认语言")
	}
	if !strings.Contains(AskerLine(nil, time.Now(), "ja"), "回答时，用日本語写") {
		t.Error("对话的语言行同一张表")
	}
}
