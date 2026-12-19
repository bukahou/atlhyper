package admin

import (
	"regexp"
	"unicode/utf8"
)

// 新建用户的账号与密码规则（只在这里定义；违反时以 FieldError 的 problem + params 交给页面）。
// 密码只限长度、不限字符种类（NIST SP 800-63B），长度按字符数（与页面说的「个字符」一致）；
// 另外不超过 bcrypt 能用到的 72 字节（多字节字符会先碰到这一条，回答同为 too_long）
const (
	usernameMinLen         = 3
	usernameMaxLen         = 32
	passwordMinLen         = 12
	passwordMaxLen         = 72
	passwordMaxBcryptBytes = 72
)

// 小写字母、数字、. _ -，字母或数字开头
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// 不合格的原因（规格 FieldError.problem）
const (
	problemTooShort       = "too_short"
	problemTooLong        = "too_long"
	problemFormat         = "format"
	problemSameAsUsername = "same_as_username"
)

// fieldProblem 某一项不合格
type fieldProblem struct {
	field   string
	problem string
	params  map[string]any
	message string // 给日志与不认 problem 的调用方看
}

// newUserProblem 新建用户的账号与密码是否合格；合格返回 nil
func newUserProblem(username, password string) *fieldProblem {
	switch {
	case len(username) < usernameMinLen:
		return &fieldProblem{"username", problemTooShort, map[string]any{"min": usernameMinLen}, "账号太短"}
	case len(username) > usernameMaxLen:
		return &fieldProblem{"username", problemTooLong, map[string]any{"max": usernameMaxLen}, "账号太长"}
	case !usernamePattern.MatchString(username):
		return &fieldProblem{"username", problemFormat, map[string]any{}, "账号只能用小写字母、数字和 . _ -，以字母或数字开头"}
	case utf8.RuneCountInString(password) < passwordMinLen:
		return &fieldProblem{"password", problemTooShort, map[string]any{"min": passwordMinLen}, "密码太短"}
	case utf8.RuneCountInString(password) > passwordMaxLen || len(password) > passwordMaxBcryptBytes:
		return &fieldProblem{"password", problemTooLong, map[string]any{"max": passwordMaxLen}, "密码太长"}
	case password == username:
		return &fieldProblem{"password", problemSameAsUsername, map[string]any{}, "密码不能与账号相同"}
	}
	return nil
}
