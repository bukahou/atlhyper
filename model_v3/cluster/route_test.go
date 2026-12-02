package cluster

import (
	"reflect"
	"testing"
)

func TestHostRoutesFrom(t *testing.T) {
	got := HostRoutesFrom(map[string][]string{
		"shop.example.com":  {"shop/web", "shop/api"},
		"a.example.com":     {"a/web"},
		"":                  {"x/y"}, // 通配：没有域名
		"empty.example.com": nil,     // 没有后端
	})
	want := []HostRoute{
		{Host: "a.example.com", Backends: []string{"a/web"}},
		{Host: "shop.example.com", Backends: []string{"shop/api", "shop/web"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("按域名排、后端排序、跳过没有域名或没有后端的：%+v", got)
	}
	if HostRoutesFrom(nil) == nil {
		t.Error("没有路由时是空列表")
	}
}
