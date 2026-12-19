package admin

import (
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/auth/accountname"
)

// 新建用户的账号与密码规则（违反时以 FieldError 的 problem + params 交给页面）。账号名规则在 accountname（配置里的第一个管理员也照它）；
// 密码只限长度、不限字符种类（NIST SP 800-63B），长度按字符数（与页面说的「个字符」一致）；
// 另外不超过 bcrypt 能用到的 72 字节（多字节字符会先碰到这一条，回答同为 too_long）
const (
	passwordMinLen         = 12
	passwordMaxLen         = 72
	passwordMaxBcryptBytes = 72
)

// 不合格的原因（规格 FieldError.problem）
const (
	problemTooShort       = accountname.ProblemTooShort
	problemTooLong        = accountname.ProblemTooLong
	problemFormat         = accountname.ProblemFormat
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
	switch accountname.Problem(username) {
	case problemTooShort:
		return &fieldProblem{"username", problemTooShort, map[string]any{"min": accountname.MinLen}, "账号太短"}
	case problemTooLong:
		return &fieldProblem{"username", problemTooLong, map[string]any{"max": accountname.MaxLen}, "账号太长"}
	case problemFormat:
		return &fieldProblem{"username", problemFormat, map[string]any{}, "账号只能用小写字母、数字和 . _ -，以字母或数字开头"}
	}
	switch {
	case utf8.RuneCountInString(password) < passwordMinLen:
		return &fieldProblem{"password", problemTooShort, map[string]any{"min": passwordMinLen}, "密码太短"}
	case utf8.RuneCountInString(password) > passwordMaxLen || len(password) > passwordMaxBcryptBytes:
		return &fieldProblem{"password", problemTooLong, map[string]any{"max": passwordMaxLen}, "密码太长"}
	case password == username:
		return &fieldProblem{"password", problemSameAsUsername, map[string]any{}, "密码不能与账号相同"}
	}
	return nil
}
