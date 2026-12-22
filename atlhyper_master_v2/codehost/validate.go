package codehost

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	shaPattern     = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	fullSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// ValidSHA 提交号：7–40 位小写十六进制
func ValidSHA(s string) bool { return shaPattern.MatchString(s) }

// FullSHA 完整的 40 位提交号（按内容寻址，结果不会变）
func FullSHA(s string) bool { return fullSHAPattern.MatchString(s) }

// SplitRepo owner/name 拆成两段；格式不对时 ErrInvalid
func SplitRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("%w: 仓库名应为 owner/repo: %q", ErrInvalid, repo)
	}
	return owner, name, nil
}

// CleanPath 仓库内路径：去掉首尾斜杠，逐段检查；⛔ 不允许 . / .. / 空段 / 反斜杠 / 控制字符（否则可以走出这个仓库，绕过仓库范围的检查）。
// allowEmpty 时空路径（仓库根）合格
func CleanPath(p string, allowEmpty bool) (string, error) {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		if allowEmpty {
			return "", nil
		}
		return "", fmt.Errorf("%w: 路径为空", ErrInvalid)
	}
	if strings.ContainsAny(trimmed, "\\\x00") {
		return "", fmt.Errorf("%w: 路径不合法: %q", ErrInvalid, p)
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: 路径不合法: %q", ErrInvalid, p)
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f {
				return "", fmt.Errorf("%w: 路径不合法: %q", ErrInvalid, p)
			}
		}
	}
	return trimmed, nil
}
