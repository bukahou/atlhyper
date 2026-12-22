package frames

import (
	"slices"
	"testing"
)

var repoTree = []string{
	"go.mod",
	"main.go",
	"cmd/checkout/main.go",
	"internal/checkout/api.go",
	"internal/checkout/store.go",
	"internal/cart/api.go",
	"atlhyper_master_v2/errorgroups/stack.go",
	"src/main/java/com/example/shop/system/CrashController.java",
	"src/main/kotlin/com/example/shop/util/HelpersKt.kt",
	"services/a/handlers/util.go",
	"services/b/handlers/util.go",
	"services/c/handlers/util.go",
	"app/views.py",
	"web/src/routes/cart.js",
}

// 四种运行时：在线上那个提交的目录树上做路径后缀匹配（至少「目录/文件名」两段，或整条仓库路径）
func TestMap_FourRuntimes(t *testing.T) {
	idx := NewIndex(repoTree, false)
	cases := []struct {
		name string
		f    Frame
		path string
		m    string
	}{
		{"Go 带 -trimpath（模块路径/包内路径）", Frame{Function: "example.com/shop/internal/checkout.(*API).Pay", File: "example.com/shop/internal/checkout/api.go", Line: 88}, "internal/checkout/api.go", MatchExact},
		{"Go 不带 -trimpath（构建机上的绝对路径）", Frame{Function: "AtlHyper/atlhyper_master_v2/errorgroups.parseStack", File: "/app/atlhyper_master_v2/errorgroups/stack.go", Line: 40}, "atlhyper_master_v2/errorgroups/stack.go", MatchExact},
		{"Go 仓库根上的文件", Frame{Function: "main.main", File: "/src/main.go", Line: 10}, "main.go", MatchExact},
		{"JVM 类全名 + 文件名", Frame{Function: "com.example.shop.system.CrashController.triggerException", File: "CrashController.java", Line: 37}, "src/main/java/com/example/shop/system/CrashController.java", MatchExact},
		{"JVM 内部类", Frame{Function: "com.example.shop.system.CrashController$Inner.run", File: "CrashController.java", Line: 50}, "src/main/java/com/example/shop/system/CrashController.java", MatchExact},
		{"Kotlin 顶层函数", Frame{Function: "com.example.shop.util.HelpersKt.format", File: "HelpersKt.kt", Line: 5}, "src/main/kotlin/com/example/shop/util/HelpersKt.kt", MatchExact},
		{"Python 绝对路径", Frame{Function: "checkout", File: "/usr/src/app/app/views.py", Line: 12}, "app/views.py", MatchExact},
		{"Python 函数名与 Go 标准库的包同名", Frame{Function: "sort", File: "/usr/src/app/app/views.py", Line: 20}, "app/views.py", MatchExact},
		{"Node file:// 地址", Frame{Function: "handler", File: "file:///srv/web/src/routes/cart.js", Line: 3}, "web/src/routes/cart.js", MatchExact},
		{"JVM 运行时的帧", Frame{Function: "jdk.internal.reflect.DirectMethodHandleAccessor.invoke", File: "DirectMethodHandleAccessor.java", Line: 103}, "", MatchNotFound},
		{"JVM 没有文件", Frame{Function: "java.lang.Thread.run", File: "Native Method"}, "", MatchNotFound},
		{"只有文件名一段对上（不够两段）", Frame{Function: "x.y", File: "/x/y/api.go", Line: 1}, "", MatchNotFound},
		{"Go 标准库（按函数名认，不去对仓库根上的 main.go）", Frame{Function: "runtime.main", File: "/usr/local/go/src/runtime/main.go", Line: 283}, "", MatchNotFound},
		{"库的路径不去对", Frame{Function: "github.com/lib/pq.(*conn).Exec", File: "/go/pkg/mod/github.com/lib/pq@v1.10.9/internal/checkout/api.go", Line: 1}, "", MatchNotFound},
	}
	for _, c := range cases {
		got := Map(idx, c.f, "")
		if got.RepoPath != c.path || got.Match != c.m {
			t.Errorf("%s：%+v", c.name, got)
		}
	}
}

// 几处同样长的后缀：先用登记的子目录缩小；还是几处就列出最多 5 个候选，⛔ 不挑一个
func TestMap_AmbiguousAndSubdir(t *testing.T) {
	idx := NewIndex(repoTree, false)
	f := Frame{Function: "shop/handlers.Util", File: "/build/handlers/util.go", Line: 9}
	got := Map(idx, f, "")
	if got.Match != MatchAmbiguous || got.RepoPath != "" || !slices.Equal(got.Candidates, []string{"services/a/handlers/util.go", "services/b/handlers/util.go", "services/c/handlers/util.go"}) {
		t.Errorf("几处：%+v", got)
	}
	if got := Map(idx, f, "services/b"); got.Match != MatchExact || got.RepoPath != "services/b/handlers/util.go" {
		t.Errorf("子目录缩小：%+v", got)
	}
	// 后缀更长的胜出（不算歧义）
	if got := Map(idx, Frame{File: "/x/internal/cart/api.go", Line: 1}, ""); got.Match != MatchExact || got.RepoPath != "internal/cart/api.go" {
		t.Errorf("更长的后缀：%+v", got)
	}
	var many []string
	for _, d := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		many = append(many, "svc/"+d+"/pkg/x.go")
	}
	if got := Map(NewIndex(many, false), Frame{File: "/build/pkg/x.go", Line: 1}, ""); got.Match != MatchAmbiguous || len(got.Candidates) != 5 {
		t.Errorf("最多 5 个候选：%+v", got)
	}
}

// 目录树被截断、树里没找到：给出逐个试读的候选路径（子目录在前，从长到短，最多 5 个）；找到了就不用试
func TestMap_TruncatedTreeProbes(t *testing.T) {
	idx := NewIndex([]string{"internal/checkout/api.go"}, true)
	if got := Map(idx, Frame{File: "example.com/shop/internal/checkout/api.go", Line: 1}, ""); got.Match != MatchExact || len(got.Probes) != 0 {
		t.Errorf("截断了但找到了：%+v", got)
	}
	got := Map(idx, Frame{File: "/app/svc/internal/billing/pay.go", Line: 1}, "svc")
	want := []string{"svc/app/svc/internal/billing/pay.go", "svc/svc/internal/billing/pay.go", "svc/internal/billing/pay.go", "svc/billing/pay.go", "app/svc/internal/billing/pay.go"}
	if got.Match != MatchNotFound || !slices.Equal(got.Probes, want) {
		t.Errorf("试读候选：%v", got.Probes)
	}
	jvm := Map(idx, Frame{Function: "com.example.shop.Pay.run", File: "Pay.java", Line: 1}, "")
	if !slices.Equal(jvm.Probes, []string{"src/main/java/com/example/shop/Pay.java", "src/main/kotlin/com/example/shop/Pay.java", "com/example/shop/Pay.java"}) {
		t.Errorf("JVM 试读候选：%v", jvm.Probes)
	}
	// 没截断时不给试读候选
	if got := Map(NewIndex(nil, false), Frame{File: "/app/x/y.go", Line: 1}, ""); len(got.Probes) != 0 {
		t.Errorf("没截断：%v", got.Probes)
	}
}
