package toolkit

import (
	"errors"
	"strings"

	"AtlHyper/common/truncate"
)

// 参数被退回的类别（日志按它统计；⛔ 不从错误文案里判断）
const (
	IssueSchema       = "schema"        // 结构不合：类型、必填、枚举、多余字段、不是 JSON（schema 校验报的，分不出更细）
	IssueTooLong      = "too_long"      // 文字超过上限
	IssueEmpty        = "empty"         // 必填的文字是空的
	IssueTooMany      = "too_many"      // 条数超过上限
	IssueOutOfRange   = "out_of_range"  // 数值不在范围里
	IssueInvalidValue = "invalid_value" // 取值按业务规则不合格（如改动不能执行）
)

// ParamIssue 参数里不合格的一处（回给模型，也进日志与调查步骤）
type ParamIssue struct {
	Field    string `json:"field"`    // JSON 里的位置，如 confirmed[2].basis
	Category string `json:"category"` // Issue* 之一
	// Section 这一处属于哪一栏（处理函数定；页面按它说哪一栏不合格）；分不出为空串
	Section string `json:"section,omitempty"`
	// Value 被退回的那个值（经 ClipValue 限长）；正文类的字段（结论、依据）⛔ 不填
	Value string `json:"value,omitempty"`
	// Detail 为什么不行，如「超过 500 字（有 734 字）」；⛔ 不带正文原文
	Detail string `json:"detail"`
}

// MaxIssueValue 退回说明与日志里带上的值最多几个字符
const MaxIssueValue = 120

// ClipValue 把要写进退回说明、日志的值限长（超出的截断加「…」）
func ClipValue(v string) string {
	return truncate.Runes(v, MaxIssueValue, "…")
}

// ParamIssuesError 处理函数逐处检查参数发现的问题（errors.Is(err, ErrInvalidParams) 为真）
type ParamIssuesError struct {
	Issues []ParamIssue
}

func (e *ParamIssuesError) Error() string {
	parts := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		parts[i] = is.Field + "：" + is.Detail
	}
	return ErrInvalidParams.Error() + "：" + strings.Join(parts, "；")
}

func (e *ParamIssuesError) Unwrap() error { return ErrInvalidParams }

// Issues 参数被退回的各处：处理函数逐处报的按它给的；schema 校验没过算一处 IssueSchema，说明是校验的原文
// （与回给模型的相同，类型不对时会带上交的值）；不是参数问题为 nil
func Issues(err error) []ParamIssue {
	var pe *ParamIssuesError
	if errors.As(err, &pe) {
		return pe.Issues
	}
	if errors.Is(err, ErrInvalidParams) {
		return []ParamIssue{{Category: IssueSchema, Detail: err.Error()}}
	}
	return nil
}
