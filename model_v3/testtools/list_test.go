package testtools

import (
	"encoding/json"
	"testing"
)

func mustNamespaces(t *testing.T, s string) Namespaces {
	t.Helper()
	var n Namespaces
	if err := n.UnmarshalText([]byte(s)); err != nil {
		t.Fatalf("%q 应能解析：%v", s, err)
	}
	return n
}

func mustPrefixes(t *testing.T, s string) EventAPIPrefixes {
	t.Helper()
	var p EventAPIPrefixes
	if err := p.UnmarshalText([]byte(s)); err != nil {
		t.Fatalf("%q 应能解析：%v", s, err)
	}
	return p
}

func TestParseNamespaces(t *testing.T) {
	n := mustNamespaces(t, " example-testing , example-tools,example-testing")
	if len(n) != 2 || n[0] != "example-testing" || n[1] != "example-tools" {
		t.Fatalf("去空白、去重：%v", n)
	}
	if got := mustNamespaces(t, ""); len(got) != 0 {
		t.Fatalf("空串 = 空名单：%v", got)
	}
	for _, bad := range []string{"a,,b", "a,", " , ", "Upper", "has space", "a/b", "-lead"} {
		var x Namespaces
		if err := x.UnmarshalText([]byte(bad)); err == nil {
			t.Errorf("%q 格式不对，应报错", bad)
		}
	}
}

func TestParseEventAPIPrefixes(t *testing.T) {
	p := mustPrefixes(t, "testing.example.com/, other.example.org/")
	if len(p) != 2 || p[0] != "testing.example.com/" || p[1] != "other.example.org/" {
		t.Fatalf("%v", p)
	}
	for _, bad := range []string{"testing.example.com", "/", "a,,b/", "Testing.example.com/", "testing example/", "testing.example.com/v1/x/"} {
		var x EventAPIPrefixes
		if err := x.UnmarshalText([]byte(bad)); err == nil {
			t.Errorf("%q 格式不对，应报错", bad)
		}
	}
}

func TestListMatches(t *testing.T) {
	l := List{Namespaces: mustNamespaces(t, "example-testing"), EventAPIPrefixes: mustPrefixes(t, "testing.example.com/")}
	if !l.HasNamespace("example-testing") || l.HasNamespace("shop") || l.HasNamespace("") {
		t.Error("命名空间按名字逐字比")
	}
	if !l.HasEventSource("testing.example.com/v1alpha1") || l.HasEventSource("v1") || l.HasEventSource("apps/v1") || l.HasEventSource("") {
		t.Error("事件来源按 API 组前缀比")
	}
	// 前缀以斜杠结尾：同名开头的别的组不算
	if l.HasEventSource("testing.example.com.other/v1") {
		t.Error("别的 API 组不应命中")
	}
	var empty List
	if !empty.IsEmpty() || empty.HasNamespace("example-testing") || empty.HasEventSource("testing.example.com/v1") {
		t.Error("空名单什么也不命中")
	}
	if l.IsEmpty() {
		t.Error("非空名单")
	}
}

func TestListJSONRoundTrip(t *testing.T) {
	l := List{Namespaces: Namespaces{"example-testing"}, EventAPIPrefixes: EventAPIPrefixes{"testing.example.com/"}}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	var back List
	if err := json.Unmarshal(b, &back); err != nil || !back.HasNamespace("example-testing") || !back.HasEventSource("testing.example.com/v1") {
		t.Fatalf("%s → %+v %v", b, back, err)
	}
	if b, _ := json.Marshal(List{}); string(b) != "{}" {
		t.Fatalf("空名单不带字段：%s", b)
	}
}
