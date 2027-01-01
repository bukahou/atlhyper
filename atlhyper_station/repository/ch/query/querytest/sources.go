package querytest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// QuerySources 查库的全部源码（不算测试与测试用的替身）：相对 query 的路径 → 内容。
// 扫源码的守卫都从这里取：只看自己那个文件夹的话，写在旁边文件夹里的就漏了
func QuerySources(t *testing.T) map[string]string {
	t.Helper()
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for filepath.Base(root) != "query" {
		if root == filepath.Dir(root) {
			t.Fatal("没找到 query 这个文件夹：挪了位置的话，这里要跟着改")
		}
		root = filepath.Dir(root)
	}
	sources := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "querytest" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		sources[filepath.ToSlash(name)] = string(text)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return sources
}
