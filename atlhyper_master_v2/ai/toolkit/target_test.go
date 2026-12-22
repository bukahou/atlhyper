package toolkit

import "testing"

// 一次工具调用看的是什么对象（从参数里取，写成 命名空间/名字）：调查步骤与提问页同一个规则
func TestCallTarget(t *testing.T) {
	for _, c := range []struct{ params, want string }{
		{`{"entity_key":"shop/pod/web-1"}`, "shop/web-1"},
		{`{"entity_key":"_cluster/node/n1"}`, "n1"},
		{`{"service":"checkout","namespace":"shop"}`, "shop/checkout"},
		{`{"kind":"Pod","namespace":"shop","name":"web-1"}`, "shop/web-1"},
		{`{"domain":"shop.example.com"}`, "shop.example.com"},
		{`{"host":"shop.example.com"}`, "shop.example.com"},
		{`{"entity_type":"pod","entity_name":"web-1","namespace":"shop"}`, "shop/web-1"},
		{`{"incident_id":"inc-1"}`, "inc-1"},
		{`{"trace_id":"abc"}`, "abc"},
		{`{"repo":"o/r","path":"main.go"}`, "o/r · main.go"},
		{`{"namespace":"shop","service":"checkout","path":"internal/checkout/api.go","startLine":10,"endLine":60}`, "shop/checkout · internal/checkout/api.go:10–60"},
		{`{"repo":"o/r","path":"api.go","startLine":5,"revision":"3333333333"}`, "o/r · api.go:5 @ 3333333"},
		{`{"repo":"o/r","sha":"abc1234"}`, "o/r"},
		{`{"action":"detail","fingerprint":"01be612507c1cd57"}`, "01be6125"},
		{`{"action":"detail","fingerprint":"abc"}`, "abc"},
		{`{"since":"1h"}`, ""},
		{`not json`, ""},
		// 只给了命名空间（列一个命名空间里的资源、事件、错误）：对象是这个命名空间
		{`{"action":"list","kind":"Pod","namespace":"shop"}`, "shop"},
		{`{"namespace":"shop","since_minutes":60}`, "shop"},
		{`{"action":"list","namespace":"shop","since":"1h"}`, "shop"},
		{`{"namespace":"_cluster"}`, ""},
	} {
		if got := CallTarget(c.params); got != c.want {
			t.Errorf("%s：%q，要 %q", c.params, got, c.want)
		}
	}
}

// 对象只是一个错误指纹时（query_errors 的 detail），换成这种错误的名字；查不到时仍是指纹的前 8 位；参数里另有对象时不查
func TestCallTargetNamed(t *testing.T) {
	var asked []string
	names := func(fp string) (string, bool) {
		asked = append(asked, fp)
		if fp == "01be612507c1cd57" {
			return "shop/checkout · TimeoutError", true
		}
		return "", false
	}
	for _, c := range []struct{ params, want string }{
		{`{"action":"detail","fingerprint":"01be612507c1cd57"}`, "shop/checkout · TimeoutError"},
		{`{"action":"detail","fingerprint":"ffffffffffffffff"}`, "ffffffff"},
		{`{"service":"checkout","namespace":"shop"}`, "shop/checkout"},
		{`{"since":"1h"}`, ""},
	} {
		if got := CallTargetNamed(c.params, names); got != c.want {
			t.Errorf("%s：%q，要 %q", c.params, got, c.want)
		}
	}
	if len(asked) != 2 {
		t.Errorf("只有对象是指纹时才查名字：%v", asked)
	}
	if got := CallTargetNamed(`{"fingerprint":"01be612507c1cd57"}`, nil); got != "01be6125" {
		t.Errorf("没接名字来源时写指纹的前 8 位：%q", got)
	}
}
