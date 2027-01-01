// Package accountname 本地账号名的规则（页面建号与配置里的第一个管理员共用这一份）
package accountname

import "regexp"

// 长度上下限（字节；规则只许 ASCII，字节即字符）
const (
	MinLen = 3
	MaxLen = 32
)

// pattern 小写字母、数字、. _ -，字母或数字开头
var pattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// 不合格的原因（与规格 FieldError.problem 同值）
const (
	ProblemTooShort = "too_short"
	ProblemTooLong  = "too_long"
	ProblemFormat   = "format"
)

// Problem 账号名不合格的原因；合格为空串
func Problem(name string) string {
	switch {
	case len(name) < MinLen:
		return ProblemTooShort
	case len(name) > MaxLen:
		return ProblemTooLong
	case !pattern.MatchString(name):
		return ProblemFormat
	}
	return ""
}
