package main

import "testing"

// 按模块条件注册的几组路由都要进路由表（AI 对话、GitHub、外部身份登录）
func TestRegisteredRoutes_IncludesOptionalModules(t *testing.T) {
	keys := map[string]bool{}
	for _, r := range registeredRoutes() {
		keys[routeKey(r.Method, r.Path)] = true
	}
	for _, want := range []string{
		"GET /health",
		"POST /api/v2/ai/chat",
		"GET /api/github/repos",
		"GET /api/v2/auth/oidc/start",
		"GET /api/v2/auth/oidc/callback",
	} {
		if !keys[want] {
			t.Errorf("路由表里没有 %s", want)
		}
	}
}

// 「不需要界面」名单里的每一条都还在路由表里：路由下线时名单要一起删
func TestNoUIRoutes_AllRegistered(t *testing.T) {
	keys := map[string]bool{}
	for _, r := range registeredRoutes() {
		keys[routeKey(r.Method, r.Path)] = true
	}
	for k, reason := range noUIRoutes {
		if reason == "" {
			t.Errorf("%s 没写原因", k)
		}
		if !keys[k] {
			t.Errorf("名单里的 %s 已不在路由表，删掉", k)
		}
	}
}

func TestSpecOperations_CarriesPermissionAndSummary(t *testing.T) {
	ops, err := specOperations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) == 0 {
		t.Fatal("规格里一个接口都没读到")
	}
	for _, op := range ops {
		if op.Method == "GET" && op.Path == "/api/v2/clusters" {
			if op.Permission != "cluster.read" || op.Summary == "" {
				t.Errorf("GET /api/v2/clusters = %+v", op)
			}
			return
		}
	}
	t.Error("规格里没读到 GET /api/v2/clusters")
}
