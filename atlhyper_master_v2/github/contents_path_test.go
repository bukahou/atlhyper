package github

import (
	"strings"
	"testing"
	"time"
)

func TestContentsURLPath(t *testing.T) {
	got, err := contentsURLPath("owner/repo", "dir/a b.yaml", "main")
	if err != nil || got != "/repos/owner/repo/contents/dir/a%20b.yaml?ref=main" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := contentsURLPath("owner/repo", "", "main"); err != nil || got != "/repos/owner/repo/contents/?ref=main" {
		t.Errorf("仓库根目录: got %q, %v", got, err)
	}
	// 经 .. 走出仓库、或用 ?/# 改写查询：一律拒绝或转义
	for _, bad := range []string{"../other/repo/contents/x", "a/../../b", "./x", "a//b"} {
		if _, err := contentsURLPath("owner/repo", bad, "main"); err == nil {
			t.Errorf("路径 %q 应拒绝", bad)
		}
	}
	if got, _ := contentsURLPath("owner/repo", "a?ref=evil#x", "main"); got != "/repos/owner/repo/contents/a%3Fref=evil%23x?ref=main" {
		t.Errorf("? 与 # 应被转义，got %q", got)
	}
	if _, err := contentsURLPath("owner/repo/x", "a", "main"); err == nil {
		t.Error("仓库名格式不对应拒绝")
	}
}

// compare 的两端只认提交号；仓库名两段各自转义
func TestCompareURLPath(t *testing.T) {
	if got, err := compareURLPath("owner/repo", "2c6be38", "53f203a9"); err != nil || got != "/repos/owner/repo/compare/2c6be38...53f203a9" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range [][2]string{{"main", "2c6be38"}, {"2c6be38", "../x"}, {"2C6BE38", "53f203a"}, {"2c6be3", "53f203a"}} {
		if _, err := compareURLPath("owner/repo", bad[0], bad[1]); err == nil {
			t.Errorf("%v 应拒绝", bad)
		}
	}
	if _, err := compareURLPath("owner/repo/x", "2c6be38", "53f203a"); err == nil {
		t.Error("仓库名格式不对应拒绝")
	}
}

func TestCommitsInRangeURLPath(t *testing.T) {
	since := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	got, err := commitsInRangeURLPath("owner/repo", "dev", since, since.Add(24*time.Hour), 30)
	if err != nil || got != "/repos/owner/repo/commits?per_page=30&sha=dev&since=2026-12-03T00%3A00%3A00Z&until=2026-12-04T00%3A00%3A00Z" {
		t.Errorf("got %q, %v", got, err)
	}
}

// 读一个提交只认提交号；仓库名两段各自转义
func TestCommitURLPath(t *testing.T) {
	if got, err := commitURLPath("owner/repo", "e1353a9"); err != nil || got != "/repos/owner/repo/commits/e1353a9" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"main", "../x", "E1353A9", "e1353a", ""} {
		if _, err := commitURLPath("owner/repo", bad); err == nil {
			t.Errorf("%q 应拒绝", bad)
		}
	}
	if _, err := commitURLPath("owner/repo/x", "e1353a9"); err == nil {
		t.Error("仓库名格式不对应拒绝")
	}
}

// 说明的标题行：第一行、去掉首尾空白
func TestCommitTitle(t *testing.T) {
	for msg, want := range map[string]string{
		"release: 一次发布 (#1)\n\n* 改了 A\n* 改了 B": "release: 一次发布 (#1)",
		"  单行说明  ": "单行说明",
		"":         "",
	} {
		if got := (Commit{Message: msg}).Title(); got != want {
			t.Errorf("Title(%q) = %q，want %q", msg, got, want)
		}
	}
}

// 列提交的地方给的标题行：超过 MaxCommitTitleRunes 个字符截短加「…」并标明截短过
func TestCommitShortTitle(t *testing.T) {
	long := strings.Repeat("长", MaxCommitTitleRunes+50)
	cases := []struct {
		msg, want string
		clipped   bool
	}{
		{"修复购物车数量上限\n\n正文", "修复购物车数量上限", false},
		{strings.Repeat("长", MaxCommitTitleRunes), strings.Repeat("长", MaxCommitTitleRunes), false},
		{long + "\n正文", strings.Repeat("长", MaxCommitTitleRunes) + "…", true},
	}
	for _, c := range cases {
		got, clipped := (Commit{Message: c.msg}).ShortTitle()
		if got != c.want || clipped != c.clipped {
			t.Errorf("ShortTitle(%d 个字符) = %d 个字符 / %v，want %d 个字符 / %v", len([]rune(c.msg)), len([]rune(got)), clipped, len([]rune(c.want)), c.clipped)
		}
	}
}

// 列最近的提交：仓库名两段各自转义、分支名按查询参数转义
func TestListCommitsURLPath(t *testing.T) {
	if got, err := listCommitsURLPath("owner/repo", "feat/x&y", 5); err != nil || got != "/repos/owner/repo/commits?per_page=5&sha=feat%2Fx%26y" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := listCommitsURLPath("owner/repo/x", "main", 5); err == nil {
		t.Error("仓库名格式不对应拒绝")
	}
}
