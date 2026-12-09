// Package testtools 测试工具名单：集群里属于测试工具的命名空间，与测试工具产生的 K8s 事件的来源（involvedObject.apiVersion 的 API 组前缀）。
// Master 从配置读，默认空（空 = 什么也不命中）。Master 与 Agent 共用这一份匹配规则。
package testtools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// List 测试工具名单
type List struct {
	Namespaces       Namespaces       `json:"namespaces,omitempty"`
	EventAPIPrefixes EventAPIPrefixes `json:"eventApiPrefixes,omitempty"`
}

// IsEmpty 名单是空的（什么也不命中）
func (l List) IsEmpty() bool { return len(l.Namespaces) == 0 && len(l.EventAPIPrefixes) == 0 }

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
