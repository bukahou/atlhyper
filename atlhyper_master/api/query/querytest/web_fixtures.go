package querytest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fixtureDir 浏览器测试用的数据：由这里的代码算出来，页面照着后端真的会给的样子测
const fixtureDir = "atlhyper_web/e2e/data/generated/"

// CheckWebFixtures 核对网页测试用的数据还是现在的代码算出来的；规则改了之后用 UPDATE_WEB_FIXTURES=1 重写一遍
func CheckWebFixtures(t *testing.T, views map[string]any) {
	t.Helper()
	root := repoRoot(t)
	for name, view := range views {
		path := filepath.Join(root, fixtureDir, name+".json")
		got, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		if os.Getenv("UPDATE_WEB_FIXTURES") != "" {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s.json 不是现在的代码算出来的：确认改动没错之后用 UPDATE_WEB_FIXTURES=1 重写，再跑网页的测试", name)
		}
	}
}

// repoRoot 仓根：从测试所在的文件夹往上找 go.mod
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	for err == nil {
		if _, missing := os.Stat(filepath.Join(dir, "go.mod")); missing == nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			t.Fatal("往上没有找到 go.mod")
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal(err)
	return ""
}
