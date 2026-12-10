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
	for name, c := range map[string]struct {
		mut            func(*Target)
		field, problem string
	}{
		"路径不以 / 开头": {func(t *Target) { t.Path = "healthz" }, "path", ProblemNotAbsolute},
		"// 开头会换主机": {func(t *Target) { t.Path = "//evil.example.com/" }, "path", ProblemDoubleSlash},
		"带 #":       {func(t *Target) { t.Path = "/a#b" }, "path", ProblemBadChar},
		"控制字符":      {func(t *Target) { t.Path = "/a\nb" }, "path", ProblemBadChar},
		"未知 expect": {func(t *Target) { t.Expect = "4xx" }, "expect", ProblemNotAllowed},
		"间隔太短":      {func(t *Target) { t.IntervalSeconds = 5 }, "intervalSeconds", ProblemOutOfRange},
		"连续失败次数为 0": {func(t *Target) { t.FailAfter = 0 }, "failAfter", ProblemOutOfRange},
		"连续失败次数太大":  {func(t *Target) { t.FailAfter = MaxFailAfter + 1 }, "failAfter", ProblemOutOfRange},
		"路径太长":      {func(t *Target) { t.Path = "/" + string(make([]byte, MaxPathLength)) }, "path", ProblemTooLong},
	} {
		tg := ok
		c.mut(&tg)
		err := tg.Validate()
		var p *TargetProblem
		if !errors.Is(err, ErrInvalidTarget) || !errors.As(err, &p) || p.Field != c.field || p.Problem != c.problem {
			t.Errorf("%s：%v", name, err)
		}
	}
}
