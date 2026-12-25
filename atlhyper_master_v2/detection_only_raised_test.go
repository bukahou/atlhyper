package atlhyper_master_v2

import "testing"

func TestOnlyRaised(t *testing.T) {
	for title, want := range map[string]bool{
		"[east] 高 · Deployment shop/web · 变重了：中 → 高":                             true,
		"[east] 高 · Deployment shop/web · 容器没就绪，2 个副本断了 1 个，剩下的还在接请求（变重了：中 → 高）": false,
	} {
		if onlyRaised(title) != want {
			t.Errorf("%s：应为 %v", title, want)
		}
	}
}
