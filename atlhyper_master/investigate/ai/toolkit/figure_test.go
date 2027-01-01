package toolkit

import "testing"

func TestFigureEnvelope(t *testing.T) {
	res, err := WithFigure("画了 checkout 的 P95", map[string]any{"kind": "series"})
	if err != nil {
		t.Fatal(err)
	}
	fm, fig, ok := SplitFigure(res)
	if !ok || fm != "画了 checkout 的 P95" || string(fig) != `{"kind":"series"}` {
		t.Errorf("拆开：%q %s %v", fm, fig, ok)
	}
	for _, plain := range []string{"普通文字", `{"rows":[1,2]}`, `{"forModel":"x"}`, `[1,2]`} {
		if _, _, ok := SplitFigure(plain); ok {
			t.Errorf("%s 不是带图的结果", plain)
		}
	}
}
