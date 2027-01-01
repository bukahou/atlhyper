package model

import "testing"

// 步骤里「看的是什么」写这种错误的名字：服务 · 类型；没有类型时服务 · 出错的操作；调用别人出的错只写方法（路径与对端是内容级）
func TestErrorGroupBrief_StepTargetName(t *testing.T) {
	for _, c := range []struct {
		b    ErrorGroupBrief
		want string
	}{
		{ErrorGroupBrief{Service: "checkout", Namespace: "shop", Type: "TimeoutError", Operation: "POST /order"}, "shop/checkout · TimeoutError"},
		{ErrorGroupBrief{Service: "checkout", Namespace: "shop", Operation: "POST /order"}, "shop/checkout · POST /order"},
		{ErrorGroupBrief{Service: "checkout", Namespace: "shop", Operation: "/v1/charge?token=x", Call: true, Peer: "pay.example.com", Method: "POST"}, "shop/checkout · POST"},
		{ErrorGroupBrief{Service: "checkout", Call: true}, "checkout"},
	} {
		if got := c.b.StepTargetName(); got != c.want {
			t.Errorf("%+v：%q，要 %q", c.b, got, c.want)
		}
	}
}
