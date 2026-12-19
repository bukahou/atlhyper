package source

import (
	"strings"
	"testing"
)

func envp(s string) *string { return &s }

// 登记算不算这个环境：不带环境的各环境都算；问的一方不分环境时都算；带了的只算那个环境（空串 = 没报环境的）
func TestRegistrationCoversEnv(t *testing.T) {
	all := Registration{Namespace: "shop", Service: "checkout"}
	dev := Registration{Namespace: "shop", Service: "checkout", Env: envp("dev")}
	bare := Registration{Namespace: "shop", Service: "checkout", Env: envp("")}
	if !all.CoversEnv(envp("prod")) || !all.CoversEnv(nil) || !dev.CoversEnv(nil) {
		t.Error("不带环境的各环境都算；不分环境的问法都算")
	}
	if !dev.CoversEnv(envp("dev")) || dev.CoversEnv(envp("prod")) || dev.CoversEnv(envp("")) {
		t.Error("带环境的只算那个环境")
	}
	if !bare.CoversEnv(envp("")) || bare.CoversEnv(envp("dev")) {
		t.Error("空串只算没报环境的")
	}
}

// 一个服务（命名空间，服务名，环境）用哪条登记：只对这个环境的优先，其次各环境都算的；别的服务名、命名空间不算
func TestRegistrationFor(t *testing.T) {
	regs := []Registration{
		{Namespace: "shop", Service: "checkout", Repo: "example-org/all"},
		{Namespace: "shop", Service: "checkout", Env: envp("prod"), Repo: "example-org/prod"},
		{Namespace: "shop-dev", Service: "checkout", Repo: "example-org/other-ns"},
	}
	if r := RegistrationFor(regs, "shop", "checkout", "prod"); r == nil || r.Repo != "example-org/prod" {
		t.Errorf("只对这个环境的优先：%+v", r)
	}
	if r := RegistrationFor(regs, "shop", "checkout", "dev"); r == nil || r.Repo != "example-org/all" {
		t.Errorf("没有这个环境的，用各环境都算的：%+v", r)
	}
	if r := RegistrationFor(regs, "shop", "gateway", "dev"); r != nil {
		t.Errorf("别的服务名不算：%+v", r)
	}
}

// 登记的名字：1–255 个字符、没有控制字符；带点、下划线、大写都可以（OTel 的服务名没有小写短横线的限制）
func TestValidName(t *testing.T) {
	for _, ok := range []string{"checkout", "Checkout.API", "shop_v2", "spring-samples", strings.Repeat("a", 255)} {
		if !ValidName(ok) {
			t.Errorf("%q 应该可以", ok)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", 256), "a\nb", "a\x00b", " lead"} {
		if ValidName(bad) {
			t.Errorf("%q 不该可以", bad)
		}
	}
}

// 子目录：仓库里的相对路径，规范化；不许 ..、开头斜杠、反斜杠
func TestCleanSubdir(t *testing.T) {
	cases := map[string]string{"": "", "services/checkout": "services/checkout", "services/checkout/": "services/checkout", "./a/b": "a/b", "a//b": "a/b"}
	for in, want := range cases {
		got, ok := CleanSubdir(in)
		if !ok || got != want {
			t.Errorf("%q → %q %v，要 %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"/abs", "../up", "a/../../b", "a\\b", ".", "a/\x01"} {
		if _, ok := CleanSubdir(bad); ok {
			t.Errorf("%q 不该认", bad)
		}
	}
}
