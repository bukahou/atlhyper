package buildinfo

import "testing"

// 流水线注入的值优先：镜像里看到的版本与镜像标签一致
func TestVersion_InjectedWins(t *testing.T) {
	version, commit = "dev-1a2b3c4", "1a2b3c4d5e6f"
	t.Cleanup(func() { version, commit = "", "" })
	if got := Version(); got != "dev-1a2b3c4" {
		t.Errorf("Version() = %q", got)
	}
	if got := Commit(); got != "1a2b3c4d5e6f" {
		t.Errorf("Commit() = %q", got)
	}
}

// 没注入时也不返回空串（测试二进制没有模块版本与提交，落到 unknown 或提交前缀）
func TestVersion_NeverEmpty(t *testing.T) {
	if Version() == "" {
		t.Error("Version() 不应为空")
	}
}

// 没有注入时说不出新旧，⛔ 不当成很旧的一版
func TestBuilt(t *testing.T) {
	if !Built().IsZero() {
		t.Error("没有注入也说得出时刻")
	}
	t.Cleanup(func() { built = "" })
	for text, want := range map[string]int64{"1767088800": 1767088800, "": 0, "0": 0, "-5": 0, "2026-12-30": 0} {
		if built = text; Built().IsZero() != (want == 0) || want != 0 && Built().Unix() != want {
			t.Errorf("注入 %q，说成 %s", text, Built())
		}
	}
}
