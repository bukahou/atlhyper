package source

import (
	"strings"
)

// RepoInputs 各来源给的仓库：镜像标注（各 Pod 的，可重复）、资源属性的值、登记
type RepoInputs struct {
	Image        []Repo
	Resource     []Repo
	Registration *Repo
}

// RepoConflict 登记的仓库与自动发现的不一致：两边都给（用的是自动发现的）
type RepoConflict struct {
	Discovered      Repo
	DiscoveredBasis string
	Registered      Repo
}

// RepoResult 合并出的仓库
type RepoResult struct {
	Repo  Repo
	Basis string // Basis*；认不出时为空
	// Conflict 登记与自动发现不一致；一致或没有登记时为 nil
	Conflict *RepoConflict
	// Ambiguous 给了几个不同仓库、所以没用的来源（Basis*）
	Ambiguous []string
}

// MergeRepo 仓库 = 镜像 > 资源属性 > 登记。同一来源给了几个不同的仓库时这一路不用（⛔ 不猜）、记进 Ambiguous；
// 登记与用上的自动发现不同时用自动发现的、标冲突
func MergeRepo(in RepoInputs) RepoResult {
	var out RepoResult
	for _, src := range []struct {
		basis string
		repos []Repo
	}{{BasisImage, in.Image}, {BasisResource, in.Resource}} {
		r, n := distinctRepo(src.repos)
		if n > 1 {
			out.Ambiguous = append(out.Ambiguous, src.basis)
			continue
		}
		if n == 1 && out.Basis == "" {
			out.Repo, out.Basis = r, src.basis
		}
	}
	if in.Registration == nil {
		return out
	}
	if out.Basis == "" {
		out.Repo, out.Basis = *in.Registration, BasisRegistration
		return out
	}
	if !SameRepo(out.Repo, *in.Registration) {
		out.Conflict = &RepoConflict{Discovered: out.Repo, DiscoveredBasis: out.Basis, Registered: *in.Registration}
	}
	return out
}

// distinctRepo 一组仓库里不同的有几个；只有一个时返回它
func distinctRepo(repos []Repo) (Repo, int) {
	var first Repo
	n := 0
	for _, r := range repos {
		if n == 0 {
			first, n = r, 1
			continue
		}
		if !SameRepo(first, r) {
			return Repo{}, 2
		}
	}
	return first, n
}

// RevisionInputs 一个 Pod 的提交来自哪几处
type RevisionInputs struct {
	// Image 这个 Pod 镜像标注里的 revision（已规范化）
	Image string
	// Resource 服务的 vcs.ref.head.revision 的值（服务级：只有一个值时才知道是这个 Pod 的）
	Resource []string
	// ImageTag 这个 Pod 镜像引用的标签末尾的提交号（RevisionOfImageRef）
	ImageTag string
	// Versions 服务的 service.version 的值（服务级）
	Versions []string
}

// PodRevision 一个 Pod 线上的提交与依据：镜像 > 资源属性（服务只有一个值时）> 版本号（标签末尾，其次 service.version
// 只给出一个提交时）；都没有时为空
func PodRevision(in RevisionInputs) (revision, basis string) {
	if rev := CleanRevision(in.Image); rev != "" {
		return rev, BasisImage
	}
	if rev, ok := onlyOne(in.Resource, CleanRevision); ok {
		return rev, BasisResource
	}
	if rev := CleanRevision(in.ImageTag); rev != "" {
		return rev, BasisVersion
	}
	if rev, ok := onlyOne(in.Versions, RevisionOfVersion); ok {
		return rev, BasisVersion
	}
	return "", ""
}

// onlyOne 一组值经 f 取出的非空结果只有一个（重复的算一个）时返回它
func onlyOne(values []string, f func(string) string) (string, bool) {
	got := ""
	for _, v := range values {
		x := f(v)
		if x == "" {
			continue
		}
		if got != "" && !strings.EqualFold(got, x) {
			return "", false
		}
		got = x
	}
	return got, got != ""
}

// StateOf 代码来源的状态与缺什么（missing 按 仓库、提交 的顺序；不缺时为空数组）
func StateOf(hasRepo, hasRevision bool) (state string, missing []string) {
	missing = []string{}
	if !hasRepo {
		missing = append(missing, MissingRepo)
	}
	if !hasRevision {
		missing = append(missing, MissingRevision)
	}
	switch len(missing) {
	case 0:
		return StateFound, missing
	case 1:
		return StatePartial, missing
	}
	return StateNone, missing
}
