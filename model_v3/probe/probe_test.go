package probe

import (
	"errors"
	"testing"
)

func TestTargetValidate(t *testing.T) {
	ok := DefaultTarget("shop.example.com")
	if err := ok.Validate(); err != nil {
		t.Fatalf("默认值合格：%v", err)
	}
	for name, mut := range map[string]func(*Target){
		"路径不以 / 开头":  func(t *Target) { t.Path = "healthz" },
		"// 开头会换主机":  func(t *Target) { t.Path = "//evil.example.com/" },
		"带 #":        func(t *Target) { t.Path = "/a#b" },
		"控制字符":       func(t *Target) { t.Path = "/a\nb" },
		"未知 expect":  func(t *Target) { t.Expect = "4xx" },
		"间隔太短":       func(t *Target) { t.IntervalSeconds = 5 },
		"连续失败次数为 0":  func(t *Target) { t.FailAfter = 0 },
		"连续失败次数太大":   func(t *Target) { t.FailAfter = MaxFailAfter + 1 },
		"路径太长":       func(t *Target) { t.Path = "/" + string(make([]byte, MaxPathLength)) },
	} {
		tg := ok
		mut(&tg)
		if err := tg.Validate(); !errors.Is(err, ErrInvalidTarget) {
			t.Errorf("%s：%v", name, err)
		}
	}
}
