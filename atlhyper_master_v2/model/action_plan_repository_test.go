package model

import "testing"

// 同一个仓库的几种写法认得出是同一个，只是标签、摘要不同的不提醒；仓库地址或路径变了的写出两边的全名
func TestRepositoryChangeOf(t *testing.T) {
	for _, same := range [][2]string{
		{"postgres:16", "postgres:17"},
		{"postgres:16", "docker.io/library/postgres:17"},
		{"library/postgres", "index.docker.io/library/postgres:17"},
		{"example/checkout:1", "docker.io/example/checkout@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
		{"ghcr.io/example/checkout:1", "GHCR.io/example/checkout:2"},
		{"registry.example.com:5000/shop/checkout:1", "registry.example.com:5000/shop/checkout"},
	} {
		if got := RepositoryChangeOf(same[0], same[1]); got != nil {
			t.Errorf("%s → %s 是同一个仓库：%+v", same[0], same[1], got)
		}
	}
	for images, want := range map[[2]string]PlanRepositoryChange{
		{"postgres:16", "ghcr.io/example/postgres:16"}:                  {"docker.io/library/postgres", "ghcr.io/example/postgres"},
		{"example/checkout:1", "examp1e/checkout:1"}:                    {"docker.io/example/checkout", "docker.io/examp1e/checkout"},
		{"registry.example.com/a:1", "registry.example.com:5000/a:1"}:   {"registry.example.com/a", "registry.example.com:5000/a"},
		{"localhost:5000/shop/checkout:1", "docker.io/shop/checkout:1"}: {"localhost:5000/shop/checkout", "docker.io/shop/checkout"},
	} {
		if got := RepositoryChangeOf(images[0], images[1]); got == nil || *got != want {
			t.Errorf("%s → %s：%+v，期望 %+v", images[0], images[1], got, want)
		}
	}
	for _, unreadable := range [][2]string{{"", "postgres:17"}, {"postgres:16", ""}, {"不是镜像", "postgres"}} {
		if got := RepositoryChangeOf(unreadable[0], unreadable[1]); got != nil {
			t.Errorf("读不出来的不猜：%v → %+v", unreadable, got)
		}
	}
}
