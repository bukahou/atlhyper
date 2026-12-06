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
		{`{"repo":"o/r","path":"main.go"}`, "o/r/main.go"},
		{`{"since":"1h"}`, ""},
		{`not json`, ""},
	} {
		if got := CallTarget(c.params); got != c.want {
			t.Errorf("%s：%q，要 %q", c.params, got, c.want)
		}
	}
}
