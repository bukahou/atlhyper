package source

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/distribution/reference"
)

// tagSHA 标签末尾的提交号：前面是开头或「-」，7–40 位十六进制（dev-2c6be38、v1.0.0-53f203a、整串提交号）。
// 只是常见写法：取到后要在仓库里查得到才算（代码改动比较两版时 404 = 不是提交）
var tagSHA = regexp.MustCompile(`(?:^|-)([0-9a-f]{7,40})$`)

// RevisionOfImageRef 镜像引用的标签末尾的提交号。按 distribution/reference 解析（⛔ 不按冒号切）：
// 「标签@摘要」只看标签；没有标签（只有摘要、或不是镜像引用）为空
func RevisionOfImageRef(ref string) string {
	named, ok := parseNamed(ref)
	if !ok {
		return ""
	}
	tagged, ok := named.(reference.Tagged)
	if !ok {
		return ""
	}
	return revisionOfTag(tagged.Tag())
}

// ImageTag 镜像引用的标签；没有标签（只有摘要）或不是镜像引用时为空
func ImageTag(ref string) string {
	named, ok := parseNamed(ref)
	if !ok {
		return ""
	}
	if tagged, ok := named.(reference.Tagged); ok {
		return tagged.Tag()
	}
	return ""
}

// RevisionOfVersion service.version 末尾的提交号：「标签@摘要」的写法（OTel Operator 按 Pod 的镜像引用注入）先去掉 @ 之后
func RevisionOfVersion(v string) string {
	v, _, _ = strings.Cut(strings.TrimSpace(v), "@")
	return revisionOfTag(v)
}

func revisionOfTag(tag string) string {
	if m := tagSHA.FindStringSubmatch(tag); m != nil {
		return m[1]
	}
	return ""
}

// ImageRepository 镜像引用的仓库路径（规范化：docker.io/library/nginx）；不是镜像引用时为空
func ImageRepository(ref string) string {
	named, ok := parseNamed(ref)
	if !ok {
		return ""
	}
	return named.Name()
}

// parseNamed 带仓库名的镜像引用；只有摘要（sha256:…）的不算（ParseNormalizedNamed 会把它当成名为 sha256 的仓库）
func parseNamed(ref string) (reference.Named, bool) {
	r, err := reference.ParseAnyReference(strings.TrimSpace(ref))
	if err != nil {
		return nil, false
	}
	named, ok := r.(reference.Named)
	return named, ok
}

// imageIDPrefixes 容器运行时给 imageID 加的前缀
var imageIDPrefixes = []string{"docker-pullable://", "docker://"}

// ParseImageID 容器状态的 imageID：「仓库@sha256:…」拆成仓库路径与摘要；只有摘要（本地构建的镜像）时仓库为空；认不出时都为空
func ParseImageID(id string) (repository, digest string) {
	id = strings.TrimSpace(id)
	for _, p := range imageIDPrefixes {
		id = strings.TrimPrefix(id, p)
	}
	if id == "" {
		return "", ""
	}
	ref, err := reference.ParseAnyReference(id)
	if err != nil {
		return "", ""
	}
	if d, ok := ref.(reference.Digested); ok {
		if named, ok := ref.(reference.Named); ok {
			return named.Name(), d.Digest().String()
		}
		return "", d.Digest().String()
	}
	return "", ""
}

// maxRevisionLen 提交标识的长度上限（Git 的提交号最长 64 位十六进制；OCI 的 revision 可以是别的写法）
const maxRevisionLen = 100

// CleanRevision 规范化提交标识：去空白、小写；带空白或控制字符、或太长的不认（空串）
func CleanRevision(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxRevisionLen || strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return ""
	}
	return strings.ToLower(s)
}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ShortRevision 显示用的短提交号：完整的十六进制提交号取前 7 位，其余原样
func ShortRevision(rev string) string {
	if fullSHA.MatchString(rev) {
		return rev[:7]
	}
	return rev
}
