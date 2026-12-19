package source

import "testing"

// 仓库地址：GitHub 的几种写法认成同一个 owner/name；账号密码、.git、末尾斜杠、查询串去掉；别的托管认得出主机、不支持
func TestParseRepoURL(t *testing.T) {
	cases := []struct {
		raw, full, url, host string
		ok                   bool
	}{
		{"https://github.com/example-org/example-repo", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"https://github.com/example-org/example-repo.git", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"https://github.com/example-org/example-repo/", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"HTTPS://GitHub.com/Example-Org/Example-Repo.git/", "Example-Org/Example-Repo", "https://github.com/Example-Org/Example-Repo", "github.com", true},
		{"https://user:secret@github.com/example-org/example-repo", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"https://github.com/example-org/example-repo/tree/main/services/checkout", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"git+https://github.com/example-org/example-repo.git", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"ssh://git@github.com/example-org/example-repo.git", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		{"https://www.github.com/example-org/example-repo?ref=x#frag", "example-org/example-repo", "https://github.com/example-org/example-repo", "github.com", true},
		// 别的托管：认得出主机，FullName 为空（不支持）
		{"https://gitlab.example.com/group/sub/project.git", "", "https://gitlab.example.com/group/sub/project", "gitlab.example.com", true},
		// 不是地址
		{"", "", "", "", false},
		{"example-org/example-repo", "", "", "", false},
		{"https://github.com/example-org", "", "", "", false},
		{"https://github.com/example-org/..", "", "", "", false},
		{"javascript:alert(1)", "", "", "", false},
	}
	for _, c := range cases {
		r, ok := ParseRepoURL(c.raw)
		if ok != c.ok || r.FullName != c.full || r.URL != c.url || r.Host != c.host {
			t.Errorf("%q → %+v ok=%v；要 full=%q url=%q host=%q ok=%v", c.raw, r, ok, c.full, c.url, c.host, c.ok)
		}
		if ok && r.Supported() != (c.full != "") {
			t.Errorf("%q 支持 = %v", c.raw, r.Supported())
		}
	}
}

// 登记里写的 owner/name：只认 GitHub 的账号名与仓库名
func TestParseRepoName(t *testing.T) {
	if r, ok := ParseRepoName("example-org/example-repo"); !ok || r.URL != "https://github.com/example-org/example-repo" {
		t.Errorf("owner/name：%+v %v", r, ok)
	}
	for _, bad := range []string{"", "example-org", "a/b/c", "example-org/..", "-bad/x", "example org/x", "https://github.com/a/b"} {
		if _, ok := ParseRepoName(bad); ok {
			t.Errorf("%q 不该认", bad)
		}
	}
}

// 比较两个仓库：大小写不敏感；不支持的托管按规范化后的地址比
func TestSameRepo(t *testing.T) {
	a, _ := ParseRepoURL("https://github.com/Example-Org/Example-Repo.git")
	b, _ := ParseRepoName("example-org/example-repo")
	c, _ := ParseRepoName("example-org/other")
	if !SameRepo(a, b) || SameRepo(a, c) {
		t.Errorf("同一个仓库认不出 / 不同的认成一个")
	}
	g1, _ := ParseRepoURL("https://gitlab.example.com/g/p.git")
	g2, _ := ParseRepoURL("https://GITLAB.example.com/g/p/")
	if !SameRepo(g1, g2) || SameRepo(g1, a) {
		t.Errorf("别的托管按地址比")
	}
}
