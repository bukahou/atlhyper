// Package testtools 测试工具名单：集群里属于测试工具的命名空间、测试工具产生的 K8s 事件的来源（involvedObject.apiVersion 的 API 组前缀），
// 与测试工具写在目标对象上的注解（按键的前缀）。
// Master 从配置读，默认空（空 = 什么也不命中）。Master 与 Agent 共用这一份匹配规则。
package testtools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// List 测试工具名单
type List struct {
	Namespaces         Namespaces         `json:"namespaces,omitempty"`
	EventAPIPrefixes   EventAPIPrefixes   `json:"eventApiPrefixes,omitempty"`
	AnnotationPrefixes AnnotationPrefixes `json:"annotationPrefixes,omitempty"`
}

// IsEmpty 名单是空的（什么也不命中）
func (l List) IsEmpty() bool {
	return len(l.Namespaces) == 0 && len(l.EventAPIPrefixes) == 0 && len(l.AnnotationPrefixes) == 0
}

// HasNamespace 命名空间在名单里（逐字比）
func (l List) HasNamespace(ns string) bool { return ns != "" && slices.Contains(l.Namespaces, ns) }

// HasEventSource K8s 事件的 involvedObject.apiVersion 以名单里某个前缀开头
func (l List) HasEventSource(apiVersion string) bool {
	for _, p := range l.EventAPIPrefixes {
		if strings.HasPrefix(apiVersion, p) {
			return true
		}
	}
	return false
}

// HasAnnotation 注解的键以名单里某个前缀开头
func (l List) HasAnnotation(key string) bool {
	for _, p := range l.AnnotationPrefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// annotationsField 对象上放注解的字段（K8s 原始对象的 metadata / 模板，与共享模型都叫这个名字）
const annotationsField = "annotations"

// DropAnnotations 解码后的 JSON（map[string]any / []any）里每个 annotations 对象去掉键命中前缀的项，就地改；
// 去掉之后变空的 annotations 整个去掉（与本来就没有注解的对象一样）。返回去掉了几个。按字段名认，⛔ 不按文本找词
func (l List) DropAnnotations(v any) int {
	if len(l.AnnotationPrefixes) == 0 {
		return 0
	}
	dropped := 0
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if ann, ok := child.(map[string]any); ok && k == annotationsField {
				n := 0
				for key := range ann {
					if l.HasAnnotation(key) {
						delete(ann, key)
						n++
					}
				}
				if n > 0 && len(ann) == 0 {
					delete(x, k)
				}
				dropped += n
				continue
			}
			dropped += l.DropAnnotations(child)
		}
	case []any:
		for _, item := range x {
			dropped += l.DropAnnotations(item)
		}
	}
	return dropped
}

// Namespaces 名单里的命名空间（逗号分隔；每项是合法的命名空间名）
type Namespaces []string

// UnmarshalText 解析逗号分隔的命名空间名：格式不对时报错（⛔ 不静默丢掉）
func (n *Namespaces) UnmarshalText(text []byte) error {
	items, err := splitList(string(text), func(s string) error {
		if errs := validation.IsDNS1123Label(s); len(errs) > 0 {
			return fmt.Errorf("%q 不是合法的命名空间名：%s", s, strings.Join(errs, "；"))
		}
		return nil
	})
	*n = items
	return err
}

// UnmarshalJSON 按数组读（随指令传给 Agent 的那一份），每项照样校验
func (n *Namespaces) UnmarshalJSON(b []byte) error { return unmarshalArray(b, n.UnmarshalText) }

// EventAPIPrefixes 事件来源前缀（逗号分隔；每项是 API 组名加斜杠，如 testing.example.com/）
type EventAPIPrefixes []string

// UnmarshalText 解析逗号分隔的 API 组前缀：必须是「API 组名/」，格式不对时报错
func (p *EventAPIPrefixes) UnmarshalText(text []byte) error {
	items, err := splitList(string(text), func(s string) error {
		group, ok := strings.CutSuffix(s, "/")
		if !ok || group == "" || strings.Contains(group, "/") {
			return fmt.Errorf("%q 须写成「API 组名/」（如 testing.example.com/）", s)
		}
		if errs := validation.IsDNS1123Subdomain(group); len(errs) > 0 {
			return fmt.Errorf("%q 的 API 组名不合法：%s", s, strings.Join(errs, "；"))
		}
		return nil
	})
	*p = items
	return err
}

// UnmarshalJSON 按数组读，每项照样校验
func (p *EventAPIPrefixes) UnmarshalJSON(b []byte) error { return unmarshalArray(b, p.UnmarshalText) }

// AnnotationPrefixes 注解键的前缀（逗号分隔）：写成「前缀段/」或「前缀段/名字开头」，也可以只写名字开头（不带前缀段的键），
// 如 testing.example.com/、testing.example.com/example-injector-、example-injector-
type AnnotationPrefixes []string

// annotationNameStart 注解键名字部分的开头：字母或数字开头，之后是字母、数字、「-」「_」「.」（可以为空：只按前缀段比）
var annotationNameStart = regexp.MustCompile(`^([A-Za-z0-9][-A-Za-z0-9_.]*)?$`)

// UnmarshalText 解析逗号分隔的注解键前缀：前缀段须是合法的 DNS 子域名、名字部分须是合法的开头，格式不对时报错
func (p *AnnotationPrefixes) UnmarshalText(text []byte) error {
	items, err := splitList(string(text), func(s string) error {
		group, name, hasGroup := strings.Cut(s, "/")
		if !hasGroup {
			group, name = "", s
		}
		if hasGroup {
			if errs := validation.IsDNS1123Subdomain(group); len(errs) > 0 {
				return fmt.Errorf("%q 的前缀段不合法：%s", s, strings.Join(errs, "；"))
			}
		}
		if !annotationNameStart.MatchString(name) || (!hasGroup && name == "") {
			return fmt.Errorf("%q 不是注解键的前缀（写成「前缀段/」或「前缀段/名字开头」，如 testing.example.com/）", s)
		}
		return nil
	})
	*p = items
	return err
}

// UnmarshalJSON 按数组读，每项照样校验
func (p *AnnotationPrefixes) UnmarshalJSON(b []byte) error { return unmarshalArray(b, p.UnmarshalText) }

// unmarshalArray JSON 字符串数组 → 逐项按配置的同一条规则校验（TextUnmarshaler 会让 encoding/json 只认字符串，这里改回认数组）
func unmarshalArray(b []byte, parse func([]byte) error) error {
	var items []string
	if err := json.Unmarshal(b, &items); err != nil {
		return err
	}
	for _, it := range items {
		if strings.Contains(it, ",") {
			return fmt.Errorf("%q 不能含逗号", it)
		}
	}
	return parse([]byte(strings.Join(items, ",")))
}

// splitList 逗号分隔、去两侧空白、去重；整串为空 = 空名单；有空项或某项不合格时报错
func splitList(text string, check func(string) error) ([]string, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var out []string
	for _, part := range strings.Split(text, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			return nil, fmt.Errorf("有空项（多余的逗号）")
		}
		if err := check(item); err != nil {
			return nil, err
		}
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out, nil
}
