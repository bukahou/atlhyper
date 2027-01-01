package testtools

import (
	"encoding/json"
	"strings"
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

func TestParseAnnotationPrefixes(t *testing.T) {
	var p AnnotationPrefixes
	if err := p.UnmarshalText([]byte(" testing.example.com/ , testing.example.com/example-injector-,example-injector-,testing.example.com/")); err != nil {
		t.Fatal(err)
	}
	if len(p) != 3 || p[0] != "testing.example.com/" || p[1] != "testing.example.com/example-injector-" || p[2] != "example-injector-" {
		t.Fatalf("去空白、去重：%v", p)
	}
	var empty AnnotationPrefixes
	if err := empty.UnmarshalText([]byte("")); err != nil || len(empty) != 0 {
		t.Fatalf("空串 = 空名单：%v %v", empty, err)
	}
	for _, bad := range []string{"a,,b", "testing.example.com/,", "Testing.example.com/", "has space/", "a/b/c", "/x", "testing.example.com/-x", "x y", "测试/"} {
		var x AnnotationPrefixes
		if err := x.UnmarshalText([]byte(bad)); err == nil {
			t.Errorf("%q 格式不对，应报错", bad)
		}
	}
}

func TestHasAnnotation(t *testing.T) {
	l := List{AnnotationPrefixes: AnnotationPrefixes{"testing.example.com/"}}
	if l.IsEmpty() {
		t.Fatal("只配了注解前缀的名单不是空的")
	}
	if !l.HasAnnotation("testing.example.com/exp-1-pod-failure-web-normal-image") {
		t.Error("命中前缀的键应命中")
	}
	for _, key := range []string{"", "example.com/keep", "testing.example.com.other/x", "kubectl.kubernetes.io/restartedAt"} {
		if l.HasAnnotation(key) {
			t.Errorf("%q 不应命中", key)
		}
	}
	if (List{}).HasAnnotation("testing.example.com/x") {
		t.Error("空名单什么也不命中")
	}
}

// 解码后的 JSON 里每个 annotations 对象去掉命中前缀的键（变空的 annotations 整个去掉）；其余字段不动
func TestDropAnnotations(t *testing.T) {
	l := List{AnnotationPrefixes: AnnotationPrefixes{"testing.example.com/"}}
	var v any
	raw := `{"metadata":{"name":"web","annotations":{"testing.example.com/a-normal-image":"img:1","example.com/keep":"k"}},
		"spec":{"template":{"metadata":{"annotations":{"testing.example.com/b":"x"}}}},
		"items":[{"annotations":{"testing.example.com/c":"y"}}],
		"labels":{"testing.example.com/d":"z"}}`
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	if n := l.DropAnnotations(v); n != 3 {
		t.Fatalf("应去掉 3 个：%d", n)
	}
	b, _ := json.Marshal(v)
	got := string(b)
	for _, gone := range []string{"a-normal-image", "testing.example.com/b", "testing.example.com/c", `"annotations":{}`} {
		if strings.Contains(got, gone) {
			t.Errorf("不应还有 %s：%s", gone, got)
		}
	}
	for _, kept := range []string{`"example.com/keep":"k"`, `"testing.example.com/d":"z"`, `"name":"web"`} {
		if !strings.Contains(got, kept) {
			t.Errorf("应留下 %s：%s", kept, got)
		}
	}
	// 阳性对照：名单为空时什么也不去
	var w any
	_ = json.Unmarshal([]byte(raw), &w)
	if n := (List{}).DropAnnotations(w); n != 0 {
		t.Fatalf("空名单不去：%d", n)
	}
}

func TestListJSONRoundTripAnnotations(t *testing.T) {
	l := List{AnnotationPrefixes: AnnotationPrefixes{"testing.example.com/"}}
	b, _ := json.Marshal(l)
	var back List
	if err := json.Unmarshal(b, &back); err != nil || !back.HasAnnotation("testing.example.com/x") {
		t.Fatalf("%s → %+v %v", b, back, err)
	}
	if err := json.Unmarshal([]byte(`{"annotationPrefixes":["Bad/"]}`), &back); err == nil {
		t.Fatal("随指令带来的前缀同样校验")
	}
}
