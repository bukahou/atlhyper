package probe

import (
	"errors"
	"fmt"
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

// 按期望算打得开的状态码类别：曲线按格计数与 Agent 查「最近一次没打开」同一份；没给期望按默认
func TestSucceededClasses(t *testing.T) {
	cases := map[string]string{Expect2xx: "[2xx]", Expect2xx3xx: "[2xx 3xx]", "": "[2xx 3xx]"}
	for expect, want := range cases {
		if got := fmt.Sprint(SucceededClasses(expect)); got != want {
			t.Errorf("%q：%s, want %s", expect, got, want)
		}
	}
	if !Succeeded(302, "", Expect2xx3xx) || Succeeded(302, "", Expect2xx) || Succeeded(200, ErrorTimeout, Expect2xx) || Succeeded(0, "", Expect2xx3xx) || !Succeeded(204, "", Expect2xx) {
		t.Error("一次结果算不算打得开")
	}
}
