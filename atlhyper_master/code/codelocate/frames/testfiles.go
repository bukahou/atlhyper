package frames

import (
	"path"
	"strings"
)

// IsTestFile 仓库路径按各语言公开的约定是不是测试文件（规则只在这一处）：
//   - Go：*_test.go
//   - JVM：Maven / Gradle 的 src/test/ 下（含测试资源）
//   - JS / TS：*.test.* 与 *.spec.*、__tests__/ 下
//   - Python：test_*.py、*_test.py、tests/ 下
func IsTestFile(repoPath string) bool {
	p := strings.ToLower(strings.TrimPrefix(repoPath, "/"))
	base := path.Base(p)
	ext := path.Ext(base)
	under := func(dir string) bool { return strings.HasPrefix(p, dir+"/") || strings.Contains(p, "/"+dir+"/") }
	if strings.HasPrefix(p, "src/test/") || strings.Contains(p, "/src/test/") {
		return true
	}
	switch ext {
	case ".go":
		return strings.HasSuffix(base, "_test.go")
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
		stem := strings.TrimSuffix(base, ext)
		return strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") || under("__tests__")
	case ".py":
		return strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") || under("tests")
	}
	return false
}
