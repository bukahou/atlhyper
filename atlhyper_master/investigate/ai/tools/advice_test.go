package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// 建议的依据与没查证过的那一点分开交：都没写的退回；交上的原样成一块给页面，模型只拿到一句确认
func TestListAdvice_NeedsBasisOrUnchecked(t *testing.T) {
	call := func(items ...model.AdviceItem) (string, []string) {
		raw, err := json.Marshal(map[string]any{"items": items})
		if err != nil {
			t.Fatal(err)
		}
		out, err := adviceTool().Call(context.Background(), "", func(string) bool { return true }, raw)
		var at []string
		for _, is := range toolkit.Issues(err) {
			at = append(at, is.Field+" "+is.Category)
		}
		return out, at
	}
	raise := model.AdviceItem{Action: "把 exporter 的 CPU 上限调到 1 核", Basis: "一半以上的时间段被限流，一次采集 0.5 秒"}
	set := model.AdviceItem{Action: "设线程数上限", Unchecked: "没有查现在的值与默认值"}
	out, issues := call(raise, set)
	forModel, figure, ok := toolkit.SplitFigure(out)
	var got model.Figure
	if issues != nil || !ok || json.Unmarshal(figure, &got) != nil || got.Kind != model.FigureKindAdvice || len(got.Advice) != 2 || got.Advice[0] != raise || got.Advice[1] != set {
		t.Fatalf("交上的：%v %s", issues, out)
	}
	if !strings.Contains(forModel, "2 条建议，其中 1 条") {
		t.Errorf("给模型的：%s", forModel)
	}
	for name, c := range map[string]struct {
		items []model.AdviceItem
		want  string
	}{
		"依据与没查证的都没写": {[]model.AdviceItem{{Action: "重启", Basis: "  "}}, "items[0].unchecked empty"},
		"没写做什么":      {[]model.AdviceItem{{Basis: "上次退出是内存超限"}}, "items[0].action empty"},
		"太长":         {[]model.AdviceItem{{Action: strings.Repeat("长", 201), Basis: "x"}}, "items[0].action too_long"},
		"一条都没有":      {[]model.AdviceItem{}, "items empty"},
		"太多":         {[]model.AdviceItem{raise, raise, raise, raise, raise, raise}, "items too_many"},
	} {
		if _, issues := call(c.items...); len(issues) != 1 || issues[0] != c.want {
			t.Errorf("%s：%v，要 %s", name, issues, c.want)
		}
	}
}
