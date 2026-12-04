package toolkit

import (
	"errors"
	"strings"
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

// ParamIssue 参数里不合格的一处。Field 与 Category 会进日志，⛔ 不放参数原文；Detail 只回给模型
type ParamIssue struct {
	Field    string // JSON 里的位置，如 confirmed[2].basis
	Category string // Issue* 之一
	Detail   string // 给模型看的说明，如「超过 500 字（有 734 字）」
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

// Issues 参数被退回的各处：处理函数逐处报的按它给的；schema 校验没过算一处 IssueSchema；不是参数问题为 nil
func Issues(err error) []ParamIssue {
	var pe *ParamIssuesError
	if errors.As(err, &pe) {
		return pe.Issues
	}
	if errors.Is(err, ErrInvalidParams) {
		return []ParamIssue{{Category: IssueSchema}}
	}
	return nil
}
