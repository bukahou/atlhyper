package aiops

import (
	"strings"
	"testing"
)

// 存库再读回还认得是哪一处；给接口的不带认同一处用的那一段；以前存下的读得回来
func TestDependencyBlame_Stored(t *testing.T) {
	one := &DependencyBlame{Kind: SharedDatabase, Name: "mysql:orders", Place: "db.data|", Callers: 1}
	other := &DependencyBlame{Kind: SharedDatabase, Name: "mysql:orders", Place: "db.staging|"}
	if one.Key() == other.Key() {
		t.Error("地址不同的两个库算成同一处")
	}
	raw, err := one.Stored()
	if err != nil {
		t.Fatal(err)
	}
	if got := ParseBlame(raw); got == nil || *got != *one {
		t.Errorf("读回 %+v，存的是 %s", got, raw)
	}
	if !strings.Contains(raw, `"name":"mysql:orders"`) || strings.Contains(raw, `"address":"db.data`) {
		t.Errorf("名字够了就不写地址：%s", raw)
	}
	old := ParseBlame(`{"kind":"database","name":"mysql:orders","callers":2,"worse":2}`)
	if old == nil || old.Shared().Title() != "mysql:orders" || old.EntityKey() != EntityKey("", SharedDatabase, "mysql:orders") {
		t.Errorf("以前存下的：%+v", old)
	}
	for _, raw := range []string{"", "{", `{"kind":"database"}`} {
		if got := ParseBlame(raw); got != nil {
			t.Errorf("%q 读成 %+v", raw, got)
		}
	}
}

func TestSharedObject_Title(t *testing.T) {
	for want, s := range map[string]SharedObject{
		"redis@cache.shop": {Kind: SharedDatabase, Name: "redis", Address: "cache.shop"},
		"redis":            {Kind: SharedDatabase, Name: "redis"},
		"edge/tunnel":      {Kind: "deployment", Namespace: "edge", Name: "tunnel"},
	} {
		if got := s.Title(); got != want {
			t.Errorf("该 %q，得 %q", want, got)
		}
	}
}
