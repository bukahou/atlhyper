package source

import (
	"slices"
	"testing"
)

func repoOf(t *testing.T, s string) Repo {
	t.Helper()
	if r, ok := ParseRepoURL(s); ok {
		return r
	}
	r, ok := ParseRepoName(s)
	if !ok {
		t.Fatalf("仓库 %q 认不出", s)
	}
	return r
}

// 仓库：各来源单独给时都认、依据写明；镜像 > 资源属性 > 登记；全缺时为空
func TestMergeRepo_EachSourceAlone(t *testing.T) {
	img := repoOf(t, "https://github.com/example-org/from-image")
	res := repoOf(t, "https://github.com/example-org/from-resource")
	reg := repoOf(t, "example-org/from-registration")
	cases := []struct {
		name  string
		in    RepoInputs
		repo  string
		basis string
	}{
		{"只有镜像", RepoInputs{Image: []Repo{img, img}}, "example-org/from-image", BasisImage},
		{"只有资源属性", RepoInputs{Resource: []Repo{res}}, "example-org/from-resource", BasisResource},
		{"只有登记", RepoInputs{Registration: &reg}, "example-org/from-registration", BasisRegistration},
		{"全缺", RepoInputs{}, "", ""},
	}
	for _, c := range cases {
		got := MergeRepo(c.in)
		if got.Repo.FullName != c.repo || got.Basis != c.basis || got.Conflict != nil {
			t.Errorf("%s：%+v", c.name, got)
		}
	}
}

// 两两：镜像与资源属性都有时听镜像（不算冲突）；登记与自动发现不同时用自动发现的、标冲突且两边都给；相同时不标
func TestMergeRepo_Pairs(t *testing.T) {
	img := repoOf(t, "https://github.com/example-org/from-image")
	res := repoOf(t, "https://github.com/example-org/from-resource")
	reg := repoOf(t, "example-org/from-registration")
	same := repoOf(t, "Example-Org/From-Image")

	if got := MergeRepo(RepoInputs{Image: []Repo{img}, Resource: []Repo{res}}); got.Basis != BasisImage || got.Conflict != nil {
		t.Errorf("镜像 > 资源属性：%+v", got)
	}
	got := MergeRepo(RepoInputs{Image: []Repo{img}, Registration: &reg})
	if got.Basis != BasisImage || got.Conflict == nil || got.Conflict.Discovered.FullName != "example-org/from-image" ||
		got.Conflict.DiscoveredBasis != BasisImage || got.Conflict.Registered.FullName != "example-org/from-registration" {
		t.Errorf("镜像与登记不同：%+v", got)
	}
	got = MergeRepo(RepoInputs{Resource: []Repo{res}, Registration: &reg})
	if got.Basis != BasisResource || got.Conflict == nil || got.Conflict.DiscoveredBasis != BasisResource {
		t.Errorf("资源属性与登记不同：%+v", got)
	}
	if got := MergeRepo(RepoInputs{Image: []Repo{img}, Registration: &same}); got.Conflict != nil || got.Basis != BasisImage {
		t.Errorf("与登记相同（大小写不同）不算冲突：%+v", got)
	}
}

// 同一来源给了几个不同的仓库：这一路不用（⛔ 不猜），标出来，往下一路找
func TestMergeRepo_AmbiguousSourceSkipped(t *testing.T) {
	a := repoOf(t, "https://github.com/example-org/a")
	b := repoOf(t, "https://github.com/example-org/b")
	res := repoOf(t, "https://github.com/example-org/from-resource")
	got := MergeRepo(RepoInputs{Image: []Repo{a, b}, Resource: []Repo{res}})
	if got.Basis != BasisResource || !slices.Contains(got.Ambiguous, BasisImage) {
		t.Errorf("镜像给了两个仓库：%+v", got)
	}
	if got := MergeRepo(RepoInputs{Image: []Repo{a, b}}); got.Repo.FullName != "" || got.Basis != "" {
		t.Errorf("只有一路且给了两个：认不出：%+v", got)
	}
}

// 提交（按 Pod）：镜像 > 资源属性（服务只有一个值时）> 版本号（标签末尾，其次 service.version）；依据写明
func TestPodRevision(t *testing.T) {
	cases := []struct {
		name       string
		in         RevisionInputs
		rev, basis string
	}{
		{"镜像", RevisionInputs{Image: "aaaaaaa1", Resource: []string{"bbbbbbb"}, ImageTag: "ccccccc"}, "aaaaaaa1", BasisImage},
		{"资源属性", RevisionInputs{Resource: []string{"bbbbbbb"}, ImageTag: "ccccccc"}, "bbbbbbb", BasisResource},
		{"资源属性有两个值（滚动发布中）认不出是哪个 Pod 的：看标签", RevisionInputs{Resource: []string{"bbbbbbb", "ddddddd"}, ImageTag: "ccccccc"}, "ccccccc", BasisVersion},
		{"标签", RevisionInputs{ImageTag: "ccccccc", Versions: []string{"1.0.0-eeeeeee"}}, "ccccccc", BasisVersion},
		{"service.version", RevisionInputs{Versions: []string{"3.5.6-b26f235@sha256:" + hex64}}, "b26f235", BasisVersion},
		{"service.version 有两个不同提交：不认", RevisionInputs{Versions: []string{"1-aaaaaaa", "1-bbbbbbb"}}, "", ""},
		{"全缺", RevisionInputs{Versions: []string{"1.4.0"}}, "", ""},
	}
	for _, c := range cases {
		rev, basis := PodRevision(c.in)
		if rev != c.rev || basis != c.basis {
			t.Errorf("%s：(%q, %q)，要 (%q, %q)", c.name, rev, basis, c.rev, c.basis)
		}
	}
}

// 状态：仓库与提交都有 found；缺一样 partial、missing 写明；都缺 none
func TestStateOf(t *testing.T) {
	cases := []struct {
		repo, rev bool
		state     string
		missing   []string
	}{
		{true, true, StateFound, []string{}},
		{false, true, StatePartial, []string{MissingRepo}},
		{true, false, StatePartial, []string{MissingRevision}},
		{false, false, StateNone, []string{MissingRepo, MissingRevision}},
	}
	for _, c := range cases {
		state, missing := StateOf(c.repo, c.rev)
		if state != c.state || !slices.Equal(missing, c.missing) {
			t.Errorf("仓库=%v 提交=%v → %s %v", c.repo, c.rev, state, missing)
		}
	}
}
