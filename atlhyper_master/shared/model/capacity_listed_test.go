package model

import (
	"slices"
	"testing"
)

// 显示名：命名空间/名字；同一命名空间里同名的不同类型再带上类型；顺序不变
func TestListedWorkloads_Labels(t *testing.T) {
	got := []string{}
	for _, w := range ListedWorkloads([]CapacityWorkload{
		{Kind: "Deployment", Namespace: "shop", Name: "agent"}, {Kind: "Deployment", Namespace: "shop-dev", Name: "agent"},
		{Kind: "Deployment", Namespace: "data", Name: "cache"}, {Kind: "StatefulSet", Namespace: "data", Name: "cache"},
	}) {
		got = append(got, w.Label)
	}
	if want := []string{"shop/agent", "shop-dev/agent", "data/deployment/cache", "data/statefulset/cache"}; !slices.Equal(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}
