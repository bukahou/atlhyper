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
