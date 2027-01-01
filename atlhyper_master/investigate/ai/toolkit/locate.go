package toolkit

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// schemaLocator schema 校验没过时找出不合格的各处（Spec.SectionOf 设了才用）：对象逐字段（缺的必填、不认识的字段）、
// 数组逐个元素往下找，报在最深的不合格处。合不合格只听校验库（每一处用这一处的子 schema 校验）；
// 说明按结构写（要什么类型、交了什么类型），⛔ 不解析校验库的原文，⛔ 不带交上来的正文
type schemaLocator struct {
	root      *jsonschema.Schema
	resolved  map[*jsonschema.Schema]*jsonschema.Resolved
	sectionOf func(field string) string
}

// newSchemaLocator 定义期把每一处子 schema 各解析一份（解析不了是编程错误，Define 报错）
func newSchemaLocator(root *jsonschema.Schema, sectionOf func(string) string) (*schemaLocator, error) {
	l := &schemaLocator{root: root, resolved: map[*jsonschema.Schema]*jsonschema.Resolved{}, sectionOf: sectionOf}
	var walk func(s *jsonschema.Schema) error
	walk = func(s *jsonschema.Schema) error {
		if s == nil || l.resolved[s] != nil {
			return nil
		}
		r, err := s.Resolve(nil)
		if err != nil {
			return err
		}
		l.resolved[s] = r
		for _, p := range s.Properties {
			if err := walk(p); err != nil {
				return err
			}
		}
		return walk(s.Items)
	}
	if err := walk(root); err != nil {
		return nil, err
	}
	return l, nil
}

// issues 整份参数里不合格的各处；一处也找不出时为 nil（调用方照旧整个算一处）
func (l *schemaLocator) issues(instance any) []ParamIssue {
	return l.at(l.root, instance, "", "")
}

func (l *schemaLocator) at(s *jsonschema.Schema, v any, path, section string) []ParamIssue {
	if r := l.resolved[s]; r == nil || r.Validate(v) == nil {
		return nil
	}
	issue := func(field, section, detail, value string) ParamIssue {
		return ParamIssue{Field: field, Category: IssueSchema, Section: section, Detail: detail, Value: value}
	}
	var out []ParamIssue
	switch val := v.(type) {
	case map[string]any:
		if !allowsType(s, "object") || s.Properties == nil {
			break
		}
		for _, name := range s.Required {
			if _, ok := val[name]; !ok {
				out = append(out, issue(joinField(path, name), l.sectionFor(path, name, section), "缺这一项（必填）", ""))
			}
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			field, sec := joinField(path, k), l.sectionFor(path, k, section)
			child, known := s.Properties[k]
			if !known {
				if closedObject(s) {
					out = append(out, issue(field, sec, "不认识这一项：这里只有 "+strings.Join(propertyNames(s), "、"), ClipValue(k)))
				}
				continue
			}
			out = append(out, l.at(child, val[k], field, sec)...)
		}
	case []any:
		if !allowsType(s, "array") || s.Items == nil {
			break
		}
		for i, item := range val {
			out = append(out, l.at(s.Items, item, fmt.Sprintf("%s[%d]", path, i), section)...)
		}
	}
	if len(out) == 0 {
		// 这一处本身不合格（类型、枚举……），下面找不到更细的
		detail, value := nodeDetail(s, v)
		out = append(out, issue(path, section, detail, value))
	}
	return out
}

// sectionFor 顶层字段按 SectionOf 定栏，往下沿用
func (l *schemaLocator) sectionFor(path, name, inherited string) string {
	if path == "" {
		return l.sectionOf(name)
	}
	return inherited
}

func joinField(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// propertyNames schema 里的字段，按发给模型的顺序
func propertyNames(s *jsonschema.Schema) []string {
	names := make([]string, 0, len(s.Properties))
	for _, n := range s.PropertyOrder {
		if _, ok := s.Properties[n]; ok && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	rest := []string{}
	for n := range s.Properties {
		if !slices.Contains(names, n) {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append(names, rest...)
}

// closedObject 对象不许有 properties 以外的字段（结构体推出来的都是：additionalProperties 是「什么都不认」）
func closedObject(s *jsonschema.Schema) bool {
	a := s.AdditionalProperties
	return a != nil && a.Not != nil
}

// schemaTypes 这一处允许的类型
func schemaTypes(s *jsonschema.Schema) []string {
	if s.Type != "" {
		return []string{s.Type}
	}
	return s.Types
}

func allowsType(s *jsonschema.Schema, t string) bool {
	types := schemaTypes(s)
	return len(types) == 0 || slices.Contains(types, t)
}

// jsonKind 解码后的值在 JSON 里是哪一类
func jsonKind(v any) string {
	switch n := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if n == math.Trunc(n) {
			return "integer"
		}
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

// nodeDetail 一处本身不合格时给模型的话：类型不对说要什么、交了什么；枚举外的值说要哪几个之一（只带这个短值）
func nodeDetail(s *jsonschema.Schema, v any) (detail, value string) {
	got := jsonKind(v)
	want := schemaTypes(s)
	if len(want) > 0 && !slices.Contains(want, got) && !(got == "integer" && slices.Contains(want, "number")) {
		return fmt.Sprintf("要是 %s，交的是 %s", strings.Join(want, " 或 "), got), ""
	}
	if len(s.Enum) > 0 {
		values := make([]string, len(s.Enum))
		for i, e := range s.Enum {
			values[i] = fmt.Sprint(e)
		}
		text, _ := v.(string)
		return "要是 " + strings.Join(values, " / ") + " 之一", ClipValue(text)
	}
	return "不合这一处的结构", ""
}
