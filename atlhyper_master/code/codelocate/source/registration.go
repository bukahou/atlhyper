package source

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"AtlHyper/model/apm"
)

// Registration 人工登记的一条：（服务命名空间，服务名，环境）→ 仓库与仓库里的子目录
type Registration struct {
	Namespace string // 链路里的服务命名空间（⛔ 不是 K8s 命名空间）
	Service   string
	// Env 只对这个环境的服务（空串 = 只对没报环境的）；nil = 各环境都算
	Env    *string
	Repo   string // owner/name（GitHub）
	Subdir string // 仓库里的相对路径；空 = 整个仓库
}

// CoversEnv 这条登记算不算这个环境的服务：不带环境的各环境都算；env 为 nil（问的一方不分环境）时都算
func (r Registration) CoversEnv(env *string) bool {
	return r.Env == nil || env == nil || *r.Env == *env
}

// RegistrationFor 一个服务（命名空间，服务名，环境）用哪条登记：只对这个环境的优先，其次各环境都算的；没有为 nil
func RegistrationFor(regs []Registration, namespace, service, env string) *Registration {
	var all *Registration
	for i := range regs {
		r := &regs[i]
		if r.Namespace != namespace || r.Service != service {
			continue
		}
		if r.Env != nil && *r.Env == env {
			return r
		}
		if r.Env == nil && all == nil {
			all = r
		}
	}
	return all
}

// MaxNameLen 登记里命名空间、服务名、环境名的长度上限
const MaxNameLen = apm.MaxServiceNameLen

// ValidName 登记里的命名空间、服务名：1–255 个字符、没有控制字符、首尾没有空白。
// OTel 的 service.name 没有「小写字母数字短横线」的限制，⛔ 不按 K8s 的名字规则卡
func ValidName(s string) bool { return validName(s, MaxNameLen) }

// ValidEnvironment 登记里的环境名：与服务名一样，只是上限更短
func ValidEnvironment(s string) bool { return validName(s, apm.MaxEnvironmentNameLen) }

func validName(s string, limit int) bool {
	if s == "" || len(s) > limit || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

// MaxSubdirLen 子目录的长度上限
const MaxSubdirLen = 512

// CleanSubdir 子目录：仓库里的相对路径，规范化后返回；空串 = 整个仓库。开头斜杠、..、反斜杠、控制字符、只有「.」都不认
func CleanSubdir(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	if len(s) > MaxSubdirLen || strings.HasPrefix(s, "/") || strings.Contains(s, "\\") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", false
		}
	}
	clean := path.Clean(s)
	if clean == "." {
		return "", false
	}
	return clean, true
}
