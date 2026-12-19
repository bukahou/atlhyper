package source

import (
	"net/url"
	"regexp"
	"strings"
)

// GitHubHost 现在只读这一种代码托管
const GitHubHost = "github.com"

// Repo 认出的代码仓库
type Repo struct {
	// Host 托管的主机名（小写）
	Host string
	// FullName owner/name（GitHub）；别的托管为空（认得出地址、读不了）
	FullName string
	// URL 规范化后的地址：https、去掉账号密码、端口以外的部分只留仓库路径，不带 .git、末尾斜杠、查询串
	URL string
}

// Supported AtlHyper 读得了这个托管上的代码（现在只有 GitHub）
func (r Repo) Supported() bool { return r.FullName != "" }

// githubName GitHub 的账号名与仓库名：字母、数字、短横线、下划线、点（账号名不以短横线开头）
var (
	githubOwner = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	githubRepo  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

// 仓库地址认的协议（OCI 的 source 是「取源码的地址」，常见写法都认）
var repoSchemes = map[string]bool{"https": true, "http": true, "ssh": true, "git": true, "git+https": true, "git+ssh": true}

// ParseRepoURL 仓库地址（镜像标注 source、资源属性 vcs.repository.url.full）。按 net/url 解析后判（⛔ 不比字符串前缀）：
// GitHub（github.com、www.github.com，大小写不敏感）取路径的头两段为 owner/name（/tree/… 这类后缀不要）；
// 别的托管只认出主机与地址、FullName 为空。不是带主机的地址、或 GitHub 的路径不够两段时 ok = false
func ParseRepoURL(raw string) (Repo, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !repoSchemes[strings.ToLower(u.Scheme)] || u.Hostname() == "" {
		return Repo{}, false
	}
	host := strings.ToLower(u.Hostname())
	segs := pathSegments(u.Path)
	if host == GitHubHost || host == "www."+GitHubHost {
		if len(segs) < 2 {
			return Repo{}, false
		}
		return githubRepoOf(segs[0], strings.TrimSuffix(segs[1], ".git"))
	}
	if len(segs) == 0 {
		return Repo{}, false
	}
	segs[len(segs)-1] = strings.TrimSuffix(segs[len(segs)-1], ".git")
	clean := url.URL{Scheme: "https", Host: host, Path: "/" + strings.Join(segs, "/")}
	if p := u.Port(); p != "" && strings.HasPrefix(strings.ToLower(u.Scheme), "http") {
		clean.Host = host + ":" + p
	}
	return Repo{Host: host, URL: clean.String()}, true
}

// ParseRepoName 登记里写的 GitHub 仓库 owner/name
func ParseRepoName(s string) (Repo, bool) {
	owner, name, ok := strings.Cut(s, "/")
	if !ok || strings.Contains(name, "/") {
		return Repo{}, false
	}
	return githubRepoOf(owner, name)
}

func githubRepoOf(owner, name string) (Repo, bool) {
	if !githubOwner.MatchString(owner) || !githubRepo.MatchString(name) || name == "." || name == ".." {
		return Repo{}, false
	}
	full := owner + "/" + name
	return Repo{Host: GitHubHost, FullName: full, URL: "https://" + GitHubHost + "/" + full}, true
}

// pathSegments 路径里非空的各段
func pathSegments(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// SameRepo 是不是同一个仓库：GitHub 按 owner/name、别的托管按规范化后的地址，大小写不敏感
func SameRepo(a, b Repo) bool {
	if a.FullName != "" || b.FullName != "" {
		return strings.EqualFold(a.FullName, b.FullName)
	}
	return a.URL != "" && strings.EqualFold(a.URL, b.URL)
}
